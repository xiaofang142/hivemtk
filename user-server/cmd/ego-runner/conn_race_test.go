package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// TestReconnectWhileSendingNoRace（F-S113-03）重连与在途 send 并发时必须无数据竞争。
//
// 场景正是离线缓冲存在的理由：任务还在跑（runTask 的 goroutine 持续 send），WS 断开、
// 重连循环换上新连接。修复前 connect 直接 `r.conn = conn`，而 send 在 writeMu 下读它，
// `go test -race` 会在此用例上报告 DATA RACE；修复后连接读写全部收口到 writeMu
// （adoptConn/currentConn/releaseConn），同一路径不再有未同步访问。
func TestReconnectWhileSendingNoRace(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, err := upgrader.Upgrade(w, req, nil)
		if err != nil {
			return
		}
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				_ = conn.Close()
				return
			}
		}
	}))
	defer srv.Close()

	r := &runner{conf: &runnerConf{
		ServerURL: "ws" + strings.TrimPrefix(srv.URL, "http"),
		Token:     "eg_1_race",
		DeviceID:  "race-device",
		// EgoBin 留空：probeEgoVersion 只走 validateEgoBin 的失败分支，不启动外部进程。
	}}
	ctx := context.Background()

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					r.send(eventLine{Type: "action", Execution: "ego-1-race"})
				}
			}
		}()
	}

	for i := 0; i < 20; i++ {
		old := r.currentConn()
		if err := r.connect(ctx); err != nil {
			close(stop)
			wg.Wait()
			t.Fatalf("第 %d 次 connect: %v", i, err)
		}
		if old != nil {
			_ = old.Close() // 模拟 readLoop 退出：旧连接关闭，下一轮换新连接
		}
		time.Sleep(time.Millisecond)
	}

	close(stop)
	wg.Wait()
	if conn := r.currentConn(); conn != nil {
		r.releaseConn(conn)
	}
}
