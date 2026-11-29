package event

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestEventBus_StopWithPublishingHandlerDoesNotDeadlock 覆盖 F-S006-03：
// handler 在收尾时发布派生事件，Stop 不得持锁等待 handler（旧实现互锁）。
func TestEventBus_StopWithPublishingHandlerDoesNotDeadlock(t *testing.T) {
	bus := New(1, 16)
	entered := make(chan struct{})
	release := make(chan struct{})
	bus.Subscribe("chain", func(evt Event) error {
		close(entered)
		<-release
		bus.Publish(Event{Topic: "chain.derived"})
		return nil
	})
	bus.Publish(Event{Topic: "chain"})
	<-entered

	done := make(chan struct{})
	go func() {
		bus.Stop()
		close(done)
	}()
	// 给 Stop 进入等待窗口的时间：旧实现此时已持有 stopMu。
	time.Sleep(50 * time.Millisecond)
	close(release)

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop 与 handler 内 Publish 互锁")
	}
}

// TestEventBus_StopGlobalWithHandlerCallingGetGlobalBus 覆盖 F-S006-03：
// StopGlobal 不得持 globalMu 调 Stop，否则 handler 内 GetGlobalBus 互锁。
func TestEventBus_StopGlobalWithHandlerCallingGetGlobalBus(t *testing.T) {
	bus := New(1, 16)
	SetGlobalBus(bus)
	t.Cleanup(func() { SetGlobalBus(nil) })

	entered := make(chan struct{})
	release := make(chan struct{})
	bus.Subscribe("global", func(evt Event) error {
		close(entered)
		<-release
		_ = GetGlobalBus()
		return nil
	})
	bus.Publish(Event{Topic: "global"})
	<-entered

	done := make(chan struct{})
	go func() {
		StopGlobal()
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	close(release)

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("StopGlobal 与 handler 内 GetGlobalBus 互锁")
	}
}

// TestEventBus_ConcurrentStopDrainsQueue 并发 Stop 必须等待同一个关闭完成，
// 已入队事件不得因早退的 Stop 而丢失。
func TestEventBus_ConcurrentStopDrainsQueue(t *testing.T) {
	bus := New(2, 64)
	var processed atomic.Int32
	bus.Subscribe("stop.concurrent", func(evt Event) error {
		processed.Add(1)
		return nil
	})
	const total = 50
	for i := 0; i < total; i++ {
		bus.Publish(Event{Topic: "stop.concurrent"})
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bus.Stop()
		}()
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("并发 Stop 未全部返回")
	}
	if got := processed.Load(); got != total {
		t.Fatalf("Stop 后事件丢失：processed=%d want=%d", got, total)
	}
	// 停止后的 Publish 必须立即丢弃，不阻塞。
	published := make(chan struct{})
	go func() {
		bus.Publish(Event{Topic: "stop.concurrent"})
		close(published)
	}()
	select {
	case <-published:
	case <-time.After(time.Second):
		t.Fatal("停止后的 Publish 阻塞")
	}
}

// TestEventBus_ConcurrentPublishAndStop 发布与关闭并发交错：Stop 必须返回，
// 不得与在途 Publish 互锁。
func TestEventBus_ConcurrentPublishAndStop(t *testing.T) {
	bus := New(4, 256)
	bus.Subscribe("conc", func(evt Event) error { return nil })

	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bus.Publish(Event{Topic: "conc"})
		}()
	}
	stopDone := make(chan struct{})
	go func() {
		bus.Stop()
		close(stopDone)
	}()
	publishDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(publishDone)
	}()
	select {
	case <-publishDone:
	case <-time.After(3 * time.Second):
		t.Fatal("并发的 Publish 被 Stop 卡住")
	}
	select {
	case <-stopDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop 未返回")
	}
}

// TestEventBus_HandlerPanicIsolated 覆盖 F-S006-04：单个 handler panic 不得
// 杀死进程/总线，后续 handler 与后续事件继续执行。
func TestEventBus_HandlerPanicIsolated(t *testing.T) {
	bus := New(1, 16)
	defer bus.Stop()

	var after atomic.Int32
	bus.Subscribe("panic", func(evt Event) error {
		panic("subscriber boom")
	})
	bus.Subscribe("panic", func(evt Event) error {
		after.Add(1)
		return nil
	})

	bus.Publish(Event{Topic: "panic"})
	waitForCondition(t, func() bool { return after.Load() == 1 }, 2*time.Second)
	if after.Load() != 1 {
		t.Fatalf("panic 后的 handler 未执行: %d", after.Load())
	}

	bus.Publish(Event{Topic: "panic"})
	waitForCondition(t, func() bool { return after.Load() == 2 }, 2*time.Second)
	if after.Load() != 2 {
		t.Fatalf("总线在 panic 后未继续工作: %d", after.Load())
	}
}

// TestEventBus_StopWithPanickingHandler Stop 不得被 panicking handler 卡死。
func TestEventBus_StopWithPanickingHandler(t *testing.T) {
	bus := New(1, 16)
	bus.Subscribe("panic.stop", func(evt Event) error {
		panic("stop-time boom")
	})
	bus.Publish(Event{Topic: "panic.stop"})

	done := make(chan struct{})
	go func() {
		bus.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop 被 panicking handler 卡住")
	}
}
