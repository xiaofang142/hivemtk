package service

import (
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service/dnc"
)

type DoNotContactService = dnc.DoNotContactService

type PhoneToOneIDResolver = dnc.PhoneToOneIDResolver

type EmailToOneIDResolver = dnc.EmailToOneIDResolver

const PhoneOneIDPrefix = dnc.PhoneOneIDPrefix

const EmailOneIDPrefix = dnc.EmailOneIDPrefix

func NewDoNotContactService(repo repository.CustomerDoNotContactRepository) *DoNotContactService {
	return dnc.NewDoNotContactService(repo)
}
