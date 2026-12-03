package service

import (
	"context"
	"errors"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/bcrypt"
	_type "hivemtk-user/internal/pkg/utils/type"
	"hivemtk-user/internal/repository"
	"strconv"
)

type UserService interface {
	RegisterUser(ctx context.Context, req *dto.CreateUserRequest) (*dto.UserResponse, error)
	GetUser(ctx context.Context, id string) (*dto.UserResponse, error)
	GetUserByUsername(ctx context.Context, username string) (*dto.UserResponse, error)
	GetUserList(ctx context.Context, page int, limit int) (*dto.GetUserListResponse, error)
	DeleteUser(ctx context.Context, id string) error
	UpdateUser(ctx context.Context, id string, req *dto.UpdateUserRequest) (*dto.UserResponse, error)
	UpdatePassword(ctx context.Context, id string, req *dto.UpdatePasswordRequest) error
	Login(ctx context.Context, req *dto.LoginRequest) (*dto.LoginResponse, error)
	InitUser(ctx context.Context, accountID string, tgID int64, FirstName string, LastName string, UserName string) (string, error)
}

type userService struct {
	userRepo repository.UserRepository
	jwtUtils *utils.JWTUtils
}

func NewUserService() UserService {
	return &userService{
		userRepo: repository.NewUserRepository(),
		jwtUtils: utils.NewJWTUtils(utils.DefaultJWTConfig),
	}
}

func (s *userService) RegisterUser(ctx context.Context, req *dto.CreateUserRequest) (*dto.UserResponse, error) {
	exists, err := s.userRepo.UsernameExists(ctx, req.Username, "")
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, errors.New("用户名已存在")
	}

	if req.Email != "" {
		exists, err = s.userRepo.EmailExists(ctx, req.Email, "")
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, errors.New("邮箱已存在")
		}
	}

	user := &model.User{
		Username: req.Username,
		Password: req.Password,
		Email:    req.Email,
		RealName: req.RealName,
		Phone:    req.Phone,
		Avatar:   req.Avatar,
		Role:     req.Role,
		Status:   1,
	}

	if err := s.userRepo.Create(ctx, user); err != nil {
		return nil, err
	}

	return &dto.UserResponse{
		ID:       user.ID,
		Username: user.Username,
		Email:    user.Email,
		RealName: user.RealName,
		Phone:    user.Phone,
		Avatar:   user.Avatar,
		Role:     user.Role,
		Status:   _type.UserStatusType(user.Status),
	}, nil
}

func (s *userService) GetUser(ctx context.Context, id string) (*dto.UserResponse, error) {
	user, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	return &dto.UserResponse{
		ID:         user.ID,
		TgID:       user.TgID,
		Username:   user.Username,
		Email:      user.Email,
		RealName:   user.RealName,
		Phone:      user.Phone,
		Avatar:     user.Avatar,
		Role:       user.Role,
		Status:     _type.UserStatusType(user.Status),
		CreateTime: user.CreateTime,
		UpdateTime: user.UpdateTime,
	}, nil
}

func (s *userService) GetUserByUsername(ctx context.Context, username string) (*dto.UserResponse, error) {
	user, err := s.userRepo.GetByUsername(ctx, username)
	if err != nil {
		return nil, err
	}

	return &dto.UserResponse{
		ID:         user.ID,
		TgID:       user.TgID,
		Username:   user.Username,
		Email:      user.Email,
		RealName:   user.RealName,
		Phone:      user.Phone,
		Avatar:     user.Avatar,
		Role:       user.Role,
		Status:     _type.UserStatusType(user.Status),
		CreateTime: user.CreateTime,
		UpdateTime: user.UpdateTime,
	}, nil
}

func (s *userService) GetUserList(ctx context.Context, page int, limit int) (*dto.GetUserListResponse, error) {
	users, total, err := s.userRepo.GetUserList(ctx, page, limit)
	if err != nil {
		return nil, err
	}

	var userResponses []*dto.UserResponse
	for _, user := range users {
		userResponses = append(userResponses, &dto.UserResponse{
			ID:         user.ID,
			TgID:       user.TgID,
			Username:   user.Username,
			Email:      user.Email,
			RealName:   user.RealName,
			Phone:      user.Phone,
			Avatar:     user.Avatar,
			Role:       user.Role,
			Status:     _type.UserStatusType(user.Status),
			CreateTime: user.CreateTime,
			UpdateTime: user.UpdateTime,
		})
	}

	return &dto.GetUserListResponse{
		Users: userResponses,
		Total: total,
	}, nil
}

func (s *userService) DeleteUser(ctx context.Context, id string) error {
	return s.userRepo.Delete(ctx, id)
}

func (s *userService) UpdateUser(ctx context.Context, id string, req *dto.UpdateUserRequest) (*dto.UserResponse, error) {
	user, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if req.Username != "" && req.Username != user.Username {
		exists, err := s.userRepo.UsernameExists(ctx, req.Username, id)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, errors.New("用户名已存在")
		}
		user.Username = req.Username
	}

	if req.Email != "" && req.Email != user.Email {
		exists, err := s.userRepo.EmailExists(ctx, req.Email, id)
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, errors.New("邮箱已存在")
		}
		user.Email = req.Email
	}

	if req.RealName != "" {
		user.RealName = req.RealName
	}
	if req.Phone != "" {
		user.Phone = req.Phone
	}
	if req.Avatar != "" {
		user.Avatar = req.Avatar
	}
	if req.Role != "" {
		user.Role = req.Role
	}
	if req.Status != nil {
		user.Status = _type.UserStatusType(*req.Status)
	}

	if err := s.userRepo.Update(ctx, user); err != nil {
		return nil, err
	}

	return &dto.UserResponse{
		ID:         user.ID,
		TgID:       user.TgID,
		Username:   user.Username,
		Email:      user.Email,
		RealName:   user.RealName,
		Phone:      user.Phone,
		Avatar:     user.Avatar,
		Role:       user.Role,
		Status:     _type.UserStatusType(user.Status),
		CreateTime: user.CreateTime,
		UpdateTime: user.UpdateTime,
	}, nil
}

func (s *userService) UpdatePassword(ctx context.Context, id string, req *dto.UpdatePasswordRequest) error {
	user, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}

	if err := bcrypt.CheckPassword(user.Password, req.OldPassword); err != nil {
		return errors.New("原密码不正确")
	}

	hashedPassword, err := bcrypt.HashPassword(req.NewPassword)
	if err != nil {
		return err
	}

	return s.userRepo.UpdatePassword(ctx, id, hashedPassword)
}

func (s *userService) Login(ctx context.Context, req *dto.LoginRequest) (*dto.LoginResponse, error) {
	user, err := s.userRepo.GetByUsername(ctx, req.Username)
	if err != nil {
		return nil, errors.New("用户名或密码错误")
	}

	if err := bcrypt.CheckPassword(user.Password, req.Password); err != nil {
		return nil, errors.New("用户名或密码错误")
	}

	if user.Status != 1 {
		return nil, errors.New("账户已被禁用")
	}

	jwtUtils := utils.NewJWTUtils(utils.DefaultJWTConfig)

	var userIDUint uint
	if v, err := strconv.ParseUint(user.ID, 10, 64); err == nil {
		userIDUint = uint(v)
	}
	tid := user.TenantID
	if tid == 0 {
		tid = tenant.DefaultTenantID
	}
	token, err := jwtUtils.GenerateTokenForTenant(userIDUint, user.Username, user.Role, "", 0, 0, tid)
	if err != nil {
		return nil, err
	}

	return &dto.LoginResponse{
		Token: token,
		User: dto.UserResponse{
			ID:         user.ID,
			TgID:       user.TgID,
			Username:   user.Username,
			Email:      user.Email,
			RealName:   user.RealName,
			Phone:      user.Phone,
			Avatar:     user.Avatar,
			Role:       user.Role,
			Status:     _type.UserStatusType(user.Status),
			CreateTime: user.CreateTime,
			UpdateTime: user.UpdateTime,
		},
	}, nil
}

func (s *userService) InitUser(ctx context.Context, accountID string, tgID int64, FirstName string, LastName string, UserName string) (string, error) {
	userId, exists := s.userRepo.UserIsExist(ctx, accountID, tgID, FirstName, LastName, UserName)
	if exists {
		return userId, nil
	}
	user := model.User{
		AccountID: accountID,
		TgID:      tgID,
		FirstName: FirstName,
		LastName:  LastName,
		UserName:  UserName,
	}
	if err := s.userRepo.Create(ctx, &user); err != nil {
		return "", err
	}
	return user.ID, nil
}
