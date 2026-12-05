package service

import (
	"context"
	"sync"
	"testing"
)

func TestHumanTaskSvcStubCfgIsRaceFree(t *testing.T) {
	stub := &stubHumanTaskCfg{value: 5}
	const n = 64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_ = stub.GetInt(context.Background(), HumanTaskConfigGroup, HumanTaskHandoffSlaKey, 5)
		}()
	}
	close(start)
	wg.Wait()
	if stub.calls != n {
		t.Errorf("calls=%d，期望 %d（丢写＝记账仍不同步）", stub.calls, n)
	}
}
