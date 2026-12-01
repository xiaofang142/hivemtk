package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

func TestWebhookLeadDiscovery_FollowsConcreteIngressWiringOrder(t *testing.T) {
	for _, discoveryFirst := range []bool{false, true} {
		svc := &WebhookService{}
		ingress := &InboxIngressService{}
		discovery := NewLeadDiscoveryServiceWithCtx(&Service{}, nil)
		if discoveryFirst {
			svc.SetLeadDiscovery(discovery)
			svc.SetIngressSvc(ingress)
		} else {
			svc.SetIngressSvc(ingress)
			svc.SetLeadDiscovery(discovery)
		}
		if ingress.leadDiscoverySvc != discovery {
			t.Fatalf("setter 顺序不得丢失真实持久化出口: discoveryFirst=%v", discoveryFirst)
		}
		replacement := &InboxIngressService{}
		svc.SetIngressSvc(replacement)
		if replacement.leadDiscoverySvc != discovery {
			t.Fatal("更换 ingress 必须保留已注入的线索出口")
		}
	}
}

type webhookContractErrorPipeline struct{ err error }

func (p webhookContractErrorPipeline) HandleIngressMessage(context.Context, *model.MessageEvent) error {
	return p.err
}

func TestWebhookIngressAdapter_DuplicateErrorBecomesExplicitResult(t *testing.T) {
	for _, duplicate := range []error{ErrMessageHubIdempotent, gorm.ErrDuplicatedKey} {
		adapter := webhookIngressAdapter{pipeline: webhookContractErrorPipeline{err: duplicate}}
		result, err := adapter.handleIngressMessageWithResult(context.Background(), &model.MessageEvent{})
		if err != nil || result == nil || !result.Accepted || !result.Duplicate {
			t.Fatalf("duplicate 必须成功 ACK 且显式阻止渠道后续副作用: result=%+v err=%v", result, err)
		}
		if err := adapter.HandleIngressMessage(context.Background(), &model.MessageEvent{}); err != nil {
			t.Fatalf("error-only 适配必须保留幂等 ACK 兼容: %v", err)
		}
	}
	boom := errors.New("持久化失败")
	result, err := (webhookIngressAdapter{pipeline: webhookContractErrorPipeline{err: boom}}).
		handleIngressMessageWithResult(context.Background(), &model.MessageEvent{})
	if !errors.Is(err, boom) || result != nil {
		t.Fatalf("非幂等故障不得转为成功: result=%+v err=%v", result, err)
	}
}
