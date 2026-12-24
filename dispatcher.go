package main

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

// uiDispatcher 是跨线程 UI 更新的统一入口（思路借鉴
// divemakeup 的 UIDispatcher，Apache-2.0；此处为本项目实现）。
//
// beta.14 保留模式下 ui/信号只能在主线程改：文件对话框、托盘、
// WebView 事件、下载进度等回调不保证在主线程，直接 Set 信号会
// 与渲染竞态甚至崩进程（选 Logo、点下载按钮两次崩溃的根因类）。
// 纪律：后台 goroutine 与外部回调一律 Post 到对应窗口，由
// ui.Context.Post 切回主线程执行；窗口视图还没挂载（Context
// 未注册）时先入有界 FIFO 队列，注册后按序重放，早期事件
// 不丢；窗口关闭/应用退出后丢弃，不泄漏、不往死窗口发。
type uiDispatcher struct {
	mu     sync.Mutex
	slots  map[string]*dispatchSlot
	closed bool
}

type dispatchSlot struct {
	post    func(func()) // 已注册窗口的投递函数（ui.Context.Post）
	pending []func()     // 未挂载时排队的回调
	dropped int          // 溢出/关闭丢弃计数（诊断用）
	closed  bool         // 窗口已关闭：后续 post 直接丢弃
}

// dispatchQueueMax 是每个窗口未挂载队列上限，溢出丢最旧。
const dispatchQueueMax = 128

func newUIDispatcher() *uiDispatcher {
	return &uiDispatcher{slots: make(map[string]*dispatchSlot)}
}

// registerContext 绑定窗口名到其 ui.Context（在视图函数里取
// ui.Current() 调用），并按序重放排队回调。重复注册以最新为准。
func (d *uiDispatcher) registerContext(name string, ctx *ui.Context) {
	if ctx == nil {
		return
	}
	d.registerPoster(name, ctx.Post)
}

func (d *uiDispatcher) registerPoster(name string, post func(func())) {
	if post == nil {
		return
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	slot := d.slotLocked(name)
	slot.post = post
	slot.closed = false
	queued := slot.pending
	slot.pending = nil
	d.mu.Unlock()
	for _, fn := range queued {
		post(fn)
	}
}

// unregister 窗口关闭时调用：解除绑定并丢弃排队回调，之后
// Post 到该窗口的回调直接丢弃（不重新排队等一个不会来的窗口）。
func (d *uiDispatcher) unregister(name string) {
	d.mu.Lock()
	slot := d.slotLocked(name)
	slot.post = nil
	slot.dropped += len(slot.pending)
	slot.pending = nil
	slot.closed = true
	d.mu.Unlock()
}

// post 把 fn 投递到指定窗口的主线程执行。窗口未挂载时排队，
// 已关闭或 dispatcher 已关闭时丢弃。任意 goroutine 可调用。
func (d *uiDispatcher) post(name string, fn func()) {
	if fn == nil {
		return
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	slot := d.slotLocked(name)
	if slot.closed {
		slot.dropped++
		d.mu.Unlock()
		return
	}
	if slot.post == nil {
		if len(slot.pending) >= dispatchQueueMax {
			copy(slot.pending, slot.pending[1:])
			slot.pending[len(slot.pending)-1] = fn
			slot.dropped++
		} else {
			slot.pending = append(slot.pending, fn)
		}
		d.mu.Unlock()
		return
	}
	post := slot.post
	d.mu.Unlock()
	post(fn)
}

// close 应用退出时调用：丢弃全部排队回调，后续 post 直接丢弃。
func (d *uiDispatcher) close() {
	d.mu.Lock()
	d.closed = true
	for _, slot := range d.slots {
		slot.dropped += len(slot.pending)
		slot.pending = nil
		slot.post = nil
		slot.closed = true
	}
	d.mu.Unlock()
}

func (d *uiDispatcher) slotLocked(name string) *dispatchSlot {
	slot := d.slots[name]
	if slot == nil {
		slot = &dispatchSlot{}
		d.slots[name] = slot
	}
	return slot
}

// pendingCount/droppedCount 供测试与诊断。
func (d *uiDispatcher) pendingCount(name string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	if slot := d.slots[name]; slot != nil {
		return len(slot.pending)
	}
	return 0
}

func (d *uiDispatcher) droppedCount(name string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	if slot := d.slots[name]; slot != nil {
		return slot.dropped
	}
	return 0
}
