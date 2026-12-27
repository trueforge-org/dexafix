package core

import (
	"sync"
	"time"
)

const maxLines = 200

// outbox hands what happens to the Listener, on a goroutine of its own. The bridge's callbacks can
// run with the agent's locks held, so they only leave a note here.
type outbox struct {
	listener Listener
	state    func() string
	interval time.Duration // between two states, so that a transfer does not flood the app

	mu      sync.Mutex
	awakes  []bool
	lines   []string
	dirty   bool
	sending bool
}

func (o *outbox) post(change func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	change()
	if !o.sending {
		o.sending = true
		go o.send()
	}
}

func (o *outbox) changed()      { o.post(func() { o.dirty = true }) }
func (o *outbox) awake(on bool) { o.post(func() { o.awakes = append(o.awakes, on) }) }

func (o *outbox) log(line string) {
	o.post(func() {
		if len(o.lines) >= maxLines {
			o.lines = o.lines[1:]
		}
		o.lines = append(o.lines, line)
	})
}

// send delivers until there is nothing left.
func (o *outbox) send() {
	for {
		o.mu.Lock()
		awakes, lines, dirty := o.awakes, o.lines, o.dirty
		o.awakes, o.lines, o.dirty = nil, nil, false
		if len(awakes) == 0 && len(lines) == 0 && !dirty {
			o.sending = false
			o.mu.Unlock()
			return
		}
		o.mu.Unlock()
		for _, on := range awakes {
			tell(func() { o.listener.KeepAwake(on) })
		}
		for _, line := range lines {
			tell(func() { o.listener.Log(line) })
		}
		if dirty {
			tell(func() { o.listener.StateChanged(o.state()) })
			time.Sleep(o.interval)
		}
	}
}

// tell calls the listener; a panic there does not end the app.
func tell(call func()) {
	defer swallow()
	call()
}
