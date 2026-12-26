package service

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/repository"
)

const channelGroupCapabilityRefreshInterval = 5 * time.Second

type channelGroupCapabilitySnapshot struct {
	capabilities map[string]map[string]bool
	version      uint64
}

var channelGroupCapabilityCache struct {
	snapshot   atomic.Pointer[channelGroupCapabilitySnapshot]
	refreshMu  sync.Mutex
	lastLoaded atomic.Int64
}

func capabilityBoolValue(raw any) (bool, bool) {
	switch value := raw.(type) {
	case bool:
		return value, true
	case string:
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "1":
			return true, true
		case "false", "0":
			return false, true
		default:
			return false, false
		}
	default:
		return false, false
	}
}

func loadChannelGroupCapabilitySnapshot(ctx context.Context, groups repository.ChannelGroupRepository) error {
	if groups == nil || !groups.Available() {
		return nil
	}
	version := channelgroup.GroupRegistryVersion()
	rows, err := groups.List(ctx, repository.ChannelGroupListOptions{})
	if err != nil {
		return err
	}
	capabilities := make(map[string]map[string]bool, len(rows))
	for i := range rows {
		code := channelgroup.Normalize(rows[i].Code)
		if code == "" {
			continue
		}
		values := make(map[string]bool)
		if seed, ok := channelgroup.SeedByCode(code); ok {
			for key, raw := range seed.Capabilities {
				if parsed, ok := capabilityBoolValue(raw); ok {
					values[key] = parsed
				}
			}
		}
		for key, raw := range rows[i].Capabilities {
			if parsed, ok := capabilityBoolValue(raw); ok {
				values[key] = parsed
			}
		}
		capabilities[code] = values
	}
	channelGroupCapabilityCache.snapshot.Store(&channelGroupCapabilitySnapshot{capabilities: capabilities, version: version})
	channelGroupCapabilityCache.lastLoaded.Store(time.Now().UnixNano())
	return nil
}

func refreshChannelGroupCapabilities(ctx context.Context, groups repository.ChannelGroupRepository) error {
	channelGroupCapabilityCache.refreshMu.Lock()
	defer channelGroupCapabilityCache.refreshMu.Unlock()
	if groups == nil || !groups.Available() {
		channelGroupCapabilityCache.snapshot.Store(nil)
		channelGroupCapabilityCache.lastLoaded.Store(time.Now().UnixNano())
		return nil
	}
	return loadChannelGroupCapabilitySnapshot(ctx, groups)
}

func RefreshChannelGroupCapabilities(ctx context.Context) error {
	return refreshChannelGroupCapabilities(ctx, repository.NewChannelGroupRepository())
}

func resetChannelGroupCapabilityCacheForTest() {
	channelGroupCapabilityCache.snapshot.Store(nil)
	channelGroupCapabilityCache.lastLoaded.Store(0)
}

func currentChannelGroupCapabilitySnapshot() *channelGroupCapabilitySnapshot {
	version := channelgroup.GroupRegistryVersion()
	snapshot := channelGroupCapabilityCache.snapshot.Load()
	lastLoaded := channelGroupCapabilityCache.lastLoaded.Load()
	if snapshot != nil && snapshot.version == version && time.Since(time.Unix(0, lastLoaded)) <= channelGroupCapabilityRefreshInterval {
		return snapshot
	}
	if !channelGroupCapabilityCache.refreshMu.TryLock() {
		return snapshot
	}
	defer channelGroupCapabilityCache.refreshMu.Unlock()
	currentVersion := channelgroup.GroupRegistryVersion()
	if latest := channelGroupCapabilityCache.snapshot.Load(); latest != nil && latest.version == currentVersion &&
		time.Since(time.Unix(0, channelGroupCapabilityCache.lastLoaded.Load())) <= channelGroupCapabilityRefreshInterval {
		return latest
	}
	groups := repository.NewChannelGroupRepository()
	if groups.Available() {
		_ = loadChannelGroupCapabilitySnapshot(context.Background(), groups)
	}
	return channelGroupCapabilityCache.snapshot.Load()
}
