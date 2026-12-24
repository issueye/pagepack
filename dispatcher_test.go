package main

import (
	"fmt"
	"sync"
	"testing"
)

// fakePoster 模拟 ui.Context.Post：记录投递并同步执行。
type fakePoster struct {
	mu  sync.Mutex
	got []string
}

func (f *fakePoster) post(fn func()) { fn() }

func (f *fakePoster) add(s string) func() {
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.got = append(f.got, s)
	}
}

func TestDispatcherQueuesBeforeRegisterAndReplaysInOrder(t *testing.T) {
	d := newUIDispatcher()
	f := &fakePoster{}
	d.post("builder", f.add("a"))
	d.post("builder", f.add("b"))
	if n := d.pendingCount("builder"); n != 2 {
		t.Fatalf("pending = %d, want 2", n)
	}
	if len(f.got) != 0 {
		t.Fatalf("ran before register: %v", f.got)
	}
	d.registerPoster("builder", f.post)
	if fmt.Sprint(f.got) != "[a b]" {
		t.Fatalf("replay order = %v, want [a b]", f.got)
	}
	if n := d.pendingCount("builder"); n != 0 {
		t.Fatalf("pending after register = %d", n)
	}
	// 注册后直接投递。
	d.post("builder", f.add("c"))
	if fmt.Sprint(f.got) != "[a b c]" {
		t.Fatalf("got = %v", f.got)
	}
	// 其它窗口互不影响：未注册的继续排队。
	d.post("app", f.add("x"))
	if n := d.pendingCount("app"); n != 1 {
		t.Fatalf("app pending = %d", n)
	}
}

func TestDispatcherOverflowDropsOldest(t *testing.T) {
	d := newUIDispatcher()
	f := &fakePoster{}
	for i := 0; i < dispatchQueueMax+5; i++ {
		d.post("w", f.add(fmt.Sprint(i)))
	}
	if n := d.pendingCount("w"); n != dispatchQueueMax {
		t.Fatalf("pending = %d, want %d", n, dispatchQueueMax)
	}
	if n := d.droppedCount("w"); n != 5 {
		t.Fatalf("dropped = %d, want 5", n)
	}
	d.registerPoster("w", f.post)
	if f.got[0] != "5" || f.got[len(f.got)-1] != fmt.Sprint(dispatchQueueMax+4) {
		t.Fatalf("kept range = %s..%s", f.got[0], f.got[len(f.got)-1])
	}
}

func TestDispatcherUnregisterDiscardsAndCloseDrops(t *testing.T) {
	d := newUIDispatcher()
	f := &fakePoster{}
	d.post("w", f.add("queued"))
	d.unregister("w")
	if n := d.pendingCount("w"); n != 0 {
		t.Fatalf("pending after unregister = %d", n)
	}
	// 关闭后 post 直接丢弃，不重新排队。
	d.post("w", f.add("late"))
	if n := d.pendingCount("w"); n != 0 {
		t.Fatalf("late post queued: %d", n)
	}
	if len(f.got) != 0 {
		t.Fatalf("ran discarded callbacks: %v", f.got)
	}
	if n := d.droppedCount("w"); n != 2 {
		t.Fatalf("dropped = %d, want 2", n)
	}
	// 重新注册（窗口重开）恢复投递。
	d.registerPoster("w", f.post)
	d.post("w", f.add("back"))
	if fmt.Sprint(f.got) != "[back]" {
		t.Fatalf("got = %v", f.got)
	}
	// close 后全部丢弃。
	d.close()
	d.post("w", f.add("after-close"))
	d.post("other", f.add("after-close"))
	if fmt.Sprint(f.got) != "[back]" {
		t.Fatalf("got after close = %v", f.got)
	}
	if n := d.pendingCount("other"); n != 0 {
		t.Fatalf("other pending = %d", n)
	}
}

func TestDispatcherNilAndConcurrentPost(t *testing.T) {
	d := newUIDispatcher()
	d.post("w", nil)
	d.registerContext("w", nil)
	if n := d.pendingCount("w"); n != 0 {
		t.Fatalf("pending = %d", n)
	}
	var mu sync.Mutex
	count := 0
	d.registerPoster("w", func(fn func()) { fn() })
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				d.post("w", func() {
					mu.Lock()
					count++
					mu.Unlock()
				})
			}
		}()
	}
	wg.Wait()
	if count != 800 {
		t.Fatalf("count = %d, want 800", count)
	}
}
