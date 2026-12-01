package service

import (
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service/dnc"
)

// 兼容别名：退订判定已下沉到 internal/service/dnc（按域拆包的前置），
// 既有装配点/控制器/测试继续用 service.* 这一层，不改调用面。
type DoNotContactService = dnc.DoNotContactService

type PhoneToOneIDResolver = dnc.PhoneToOneIDResolver

type EmailToOneIDResolver = dnc.EmailToOneIDResolver

const PhoneOneIDPrefix = dnc.PhoneOneIDPrefix

// EmailOneIDPrefix 邮箱维度归一键前缀（与 email 首身份客户的 UnifiedID 同形）。
const EmailOneIDPrefix = dnc.EmailOneIDPrefix

func NewDoNotContactService(repo repository.CustomerDoNotContactRepository) *DoNotContactService {
	return dnc.NewDoNotContactService(repo)
}
