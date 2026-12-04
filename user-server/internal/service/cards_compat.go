package service

import (
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service/cards"
)

type PlatformCardStatsService = cards.PlatformCardStatsService

type DouyinCardService = cards.DouyinCardService

type DouyinCardStatsService = cards.DouyinCardStatsService

type KuaishouCardService = cards.KuaishouCardService

type KuaishouCardStatsService = cards.KuaishouCardStatsService

type ShortLinkService = cards.ShortLinkService

type TikTokCardService = cards.TikTokCardService

type XiaohongshuCardService = cards.XiaohongshuCardService

type XiaohongshuCardStatsService = cards.XiaohongshuCardStatsService

type XianyuCardService = cards.XianyuCardService

type XianyuCardStatsService = cards.XianyuCardStatsService

func NewDouyinCardService(db any) DouyinCardService {
	return cards.NewDouyinCardService(db)
}

func NewDouyinCardStatsService(repo repository.DouyinCardStatsRepository) DouyinCardStatsService {
	return cards.NewDouyinCardStatsService(repo)
}

func NewKuaishouCardService(db any) KuaishouCardService {
	return cards.NewKuaishouCardService(db)
}

func NewKuaishouCardStatsService(repo repository.KuaishouCardStatsRepository) *KuaishouCardStatsService {
	return cards.NewKuaishouCardStatsService(repo)
}

func NewShortLinkService(shortLinkRepo repository.ShortLinkRepository, domainRepo repository.DomainPoolRepository, accessRepo repository.ShortLinkAccessRepository) ShortLinkService {
	return cards.NewShortLinkService(shortLinkRepo, domainRepo, accessRepo)
}

func NewTikTokCardService() TikTokCardService {
	return cards.NewTikTokCardService()
}

func NewXiaohongshuCardService(repo repository.XiaohongshuCardRepository, shortLinkService ShortLinkService, domainPoolService cards.DomainPoolResolver) XiaohongshuCardService {
	return cards.NewXiaohongshuCardService(repo, shortLinkService, domainPoolService)
}

func NewXiaohongshuCardStatsService(repo repository.XiaohongshuCardStatsRepository) XiaohongshuCardStatsService {
	return cards.NewXiaohongshuCardStatsService(repo)
}

func NewXianyuCardService(db any) XianyuCardService {
	return cards.NewXianyuCardService(db)
}

func NewXianyuCardStatsService(db any) XianyuCardStatsService {
	return cards.NewXianyuCardStatsService(db)
}

func NewPlatformDouyinCardStatsAdapter(inner DouyinCardStatsService) PlatformCardStatsService {
	return cards.NewPlatformDouyinCardStatsAdapter(inner)
}

func NewPlatformKuaishouCardStatsAdapter(inner *KuaishouCardStatsService) PlatformCardStatsService {
	return cards.NewPlatformKuaishouCardStatsAdapter(inner)
}

func NewPlatformXiaohongshuCardStatsAdapter(inner XiaohongshuCardStatsService) PlatformCardStatsService {
	return cards.NewPlatformXiaohongshuCardStatsAdapter(inner)
}

func NewPlatformXianyuCardStatsAdapter(inner XianyuCardStatsService) PlatformCardStatsService {
	return cards.NewPlatformXianyuCardStatsAdapter(inner)
}

func NewPlatformTiktokCardStatsAdapter(inner TikTokCardService) PlatformCardStatsService {
	return cards.NewPlatformTiktokCardStatsAdapter(inner)
}
