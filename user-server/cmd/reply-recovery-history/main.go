package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"time"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/secrets"

	"gorm.io/gorm"
	gormLogger "gorm.io/gorm/logger"
)

type historyBoundaryRepository interface {
	ReadReplyRecoveryHistoryBoundary(context.Context, uint) (*repository.ReplyRecoveryHistoryBoundary, error)
	HoldReplyRecoveryHistory(context.Context, uint, uint) (*repository.ReplyRecoveryHistoryBoundary, error)
	FreezeReplyRecoveryHistory(context.Context, uint, uint) (*repository.ReplyRecoveryHistoryBoundary, error)
	CheckReplyRecoveryHistoryAudit(context.Context, uint, *repository.ReplyRecoveryHistoryBoundary, uint) error
}

type historyRuntime struct {
	repository historyBoundaryRepository
	instance   string
	database   string
	close      func() error
}

type historyCommandOptions struct {
	action string
	tenant uint
	actor  uint
}

type historyCommandOutput struct {
	Instance     string `json:"instance"`
	Database     string `json:"database"`
	Tenant       uint   `json:"tenant"`
	Phase        string `json:"phase"`
	MaxHubID     string `json:"maxHubID"`
	RepeatedSame *bool  `json:"repeatedSame"`
}

var errHistoryArguments = errors.New("必须显式指定 --action=read|hold|freeze 和正整数 --tenant；写动作还需正整数 --actor，read 不接受 --actor")

func parseHistoryArguments(arguments []string) (historyCommandOptions, error) {
	flags := flag.NewFlagSet("reply-recovery-history", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	action := flags.String("action", "", "read|hold|freeze")
	tenantArgument := flags.String("tenant", "", "tenant id")
	actorArgument := flags.String("actor", "", "write actor id")
	if err := flags.Parse(arguments); err != nil || flags.NArg() != 0 {
		return historyCommandOptions{}, errHistoryArguments
	}
	tenantID, err := parseHistoryIdentity(*tenantArgument)
	if err != nil {
		return historyCommandOptions{}, errHistoryArguments
	}
	options := historyCommandOptions{action: *action, tenant: tenantID}
	actorSupplied := false
	flags.Visit(func(argument *flag.Flag) {
		if argument.Name == "actor" {
			actorSupplied = true
		}
	})
	switch options.action {
	case "read":
		if actorSupplied {
			return historyCommandOptions{}, errHistoryArguments
		}
	case "hold", "freeze":
		options.actor, err = parseHistoryIdentity(*actorArgument)
		if err != nil {
			return historyCommandOptions{}, errHistoryArguments
		}
	default:
		return historyCommandOptions{}, errHistoryArguments
	}
	return options, nil
}

func parseHistoryIdentity(argument string) (uint, error) {
	identity, err := strconv.ParseUint(argument, 10, strconv.IntSize-1)
	if err != nil || identity == 0 || strconv.FormatUint(identity, 10) != argument {
		return 0, errHistoryArguments
	}
	return uint(identity), nil
}

func sameHistoryBoundary(first, second *repository.ReplyRecoveryHistoryBoundary) bool {
	return first != nil && second != nil && *first == *second
}

func reportHistoryFailure(stderr io.Writer, message string, code int) int {
	if _, err := fmt.Fprintln(stderr, message); err != nil {
		return 1
	}
	return code
}

func runHistoryCommand(ctx context.Context, arguments []string, stdout, stderr io.Writer, open func(context.Context) (historyRuntime, error)) (code int) {
	var runtime historyRuntime
	runtimeOpened := false
	var successfulOutput *historyCommandOutput
	defer func() {
		panicValue := recover()
		if runtimeOpened && runtime.close != nil {
			closeError := runtime.close()
			runtime.close = nil
			if closeError != nil && code == 0 {
				code = reportHistoryFailure(stderr, "数据库连接关闭失败；结果未确认，使用 read 复核", 1)
				successfulOutput = nil
			}
		}
		if panicValue != nil {
			code = reportHistoryFailure(stderr, "历史边界命令失败；底层错误已脱敏，写入结果须用 read 复核", 1)
			successfulOutput = nil
		}
		if code == 0 && successfulOutput != nil {
			if err := json.NewEncoder(stdout).Encode(successfulOutput); err != nil {
				code = reportHistoryFailure(stderr, "历史边界结果输出失败；使用 read 复核", 1)
			}
		}
	}()
	options, err := parseHistoryArguments(arguments)
	if err != nil {
		return reportHistoryFailure(stderr, errHistoryArguments.Error(), 2)
	}
	ctx, cancel := context.WithTimeout(tenant.OnlyTenant(ctx, options.tenant), 30*time.Second)
	defer cancel()
	runtime, err = open(ctx)
	runtimeOpened = true
	if err != nil || runtime.repository == nil {
		return reportHistoryFailure(stderr, "配置或数据库初始化失败；仅使用受信运行时配置，底层错误已脱敏", 1)
	}
	boundary, err := runtime.repository.ReadReplyRecoveryHistoryBoundary(ctx, options.tenant)
	if err != nil {
		return reportHistoryFailure(stderr, "历史边界读取失败；未执行写动作，底层错误已脱敏", 1)
	}
	output := historyCommandOutput{Instance: runtime.instance, Database: runtime.database, Tenant: options.tenant, Phase: "absent"}
	if options.action != "read" {
		before := boundary
		if options.action == "hold" {
			boundary, err = runtime.repository.HoldReplyRecoveryHistory(ctx, options.tenant, options.actor)
		} else {
			boundary, err = runtime.repository.FreezeReplyRecoveryHistory(ctx, options.tenant, options.actor)
		}
		if err != nil || boundary == nil {
			return reportHistoryFailure(stderr, "历史边界写入未确认；保留服务停止，使用 read 复核，底层错误已脱敏", 1)
		}
		readback, err := runtime.repository.ReadReplyRecoveryHistoryBoundary(ctx, options.tenant)
		if err != nil || !sameHistoryBoundary(boundary, readback) {
			return reportHistoryFailure(stderr, "历史边界写入后读回不符；保留服务停止并重新 read", 1)
		}
		repeated := sameHistoryBoundary(before, readback)
		auditActor := options.actor
		if repeated {
			auditActor = 0
		}
		if err := runtime.repository.CheckReplyRecoveryHistoryAudit(ctx, options.tenant, readback, auditActor); err != nil {
			return reportHistoryFailure(stderr, "历史边界审计读回未确认；保留服务停止，不得删除或重设边界", 1)
		}
		boundary = readback
		output.RepeatedSame = &repeated
	}
	if boundary != nil {
		output.Phase = boundary.Phase
		output.MaxHubID = boundary.MaxHubID
	}
	successfulOutput = &output
	return 0
}

func openHistoryRuntime(ctx context.Context) (historyRuntime, error) {
	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		return historyRuntime{}, errors.New("explicit CONFIG_PATH required")
	}
	configFile, err := os.Open(configPath)
	if err != nil {
		return historyRuntime{}, errors.New("configuration unavailable")
	}
	configurationStat, statError := configFile.Stat()
	closeError := configFile.Close()
	if statError != nil || closeError != nil || !configurationStat.Mode().IsRegular() {
		return historyRuntime{}, errors.New("configuration unavailable")
	}
	appConfig := config.GetAppConfig()
	if err := appConfig.Validate(); err != nil {
		return historyRuntime{}, errors.New("configuration invalid")
	}
	if !safeHistoryTarget(appConfig.Database.Postgres.Host, true) || !safeHistoryTarget(appConfig.Database.Postgres.DBName, false) {
		return historyRuntime{}, errors.New("database target invalid")
	}
	if _, err := tenant.InitFromEnv(); err != nil {
		return historyRuntime{}, errors.New("tenant mode invalid")
	}
	if err := secrets.InitFromEnv(); err != nil || !secrets.Ready() {
		return historyRuntime{}, errors.New("runtime audit encryption unavailable")
	}
	if err := ctx.Err(); err != nil {
		return historyRuntime{}, err
	}
	db.InitDB()
	database := db.GetDB()
	if database == nil {
		return historyRuntime{}, errors.New("database unavailable")
	}
	connection, err := database.DB()
	if err != nil {
		return historyRuntime{}, errors.New("database unavailable")
	}
	database = database.Session(&gorm.Session{Logger: gormLogger.Default.LogMode(gormLogger.Silent)})
	return historyRuntime{
		repository: repository.NewTenantConfigParamRepository(database),
		instance:   net.JoinHostPort(appConfig.Database.Postgres.Host, strconv.Itoa(appConfig.Database.Postgres.Port)),
		database:   appConfig.Database.Postgres.DBName,
		close:      connection.Close,
	}, nil
}

func safeHistoryTarget(value string, host bool) bool {
	if value == "" || len(value) > 253 {
		return false
	}
	for _, character := range value {
		if character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9' || character == '_' || character == '-' || host && (character == '.' || character == ':') {
			continue
		}
		return false
	}
	return true
}

func runHistoryProcess(arguments []string) (code int) {
	stdout, stderr := os.Stdout, os.Stderr
	sink, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return reportHistoryFailure(stderr, "无法初始化安全输出，未连接数据库", 1)
	}
	defer func() {
		closeError := sink.Close()
		if closeError != nil && code == 0 {
			code = reportHistoryFailure(stderr, "安全输出通道关闭失败", 1)
		}
	}()
	os.Stdout, os.Stderr = sink, sink
	defer func() { os.Stdout, os.Stderr = stdout, stderr }()
	log.SetOutput(sink)
	gormLogger.Default = gormLogger.New(log.New(sink, "", 0), gormLogger.Config{LogLevel: gormLogger.Silent, ParameterizedQueries: true})
	logger.InitLogger(logger.LoggingConfig{Level: "error", Format: "json", Output: "stdout", Component: "reply-recovery-history"})
	return runHistoryCommand(context.Background(), arguments, stdout, stderr, openHistoryRuntime)
}

func main() {
	os.Exit(runHistoryProcess(os.Args[1:]))
}
