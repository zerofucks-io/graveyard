package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// bar is a tqdm-style progress line. It redraws on a timer, so it keeps moving
// even in stages that can't report how far along they are.
type bar struct {
	mu          sync.Mutex
	stage       string
	done, total int64
	began       time.Time
	quit, ended chan struct{}
}

func newBar() *bar {
	b := &bar{began: time.Now(), quit: make(chan struct{}), ended: make(chan struct{})}
	if !terminal(os.Stdout) {
		close(b.ended)
		return b
	}
	go func() {
		defer close(b.ended)
		t := time.NewTicker(80 * time.Millisecond)
		defer t.Stop()
		for tick := 0; ; tick++ {
			select {
			case <-b.quit:
				fmt.Print("\r\x1b[K")
				return
			case <-t.C:
				b.mu.Lock()
				line := barLine(b.stage, b.done, b.total, time.Since(b.began), tick)
				b.mu.Unlock()
				fmt.Print("\r\x1b[K  " + line)
			}
		}
	}()
	return b
}

func (b *bar) set(stage string, done, total int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if stage != b.stage {
		b.stage, b.began = stage, time.Now()
	}
	b.done, b.total = done, total
}

// stop clears the line and waits until nothing more will be drawn.
func (b *bar) stop() {
	close(b.quit)
	<-b.ended
}

func clock(d time.Duration) string {
	s := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

func barLine(stage string, done, total int64, took time.Duration, tick int) string {
	if stage == "" {
		return ""
	}
	rate := float64(done) / max(took.Seconds(), 0.001)
	if total <= 0 {
		out := fmt.Sprintf("%-10s %c ", stage, []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")[tick%10])
		if done > 0 {
			out += size(done) + " "
		}
		return out + grey("["+clock(took)+"]")
	}
	const width = 24
	part := min(float64(done)/float64(total), 1)
	full := int(part * width)
	left := "--:--"
	if done > 0 {
		left = clock(time.Duration(float64(max(total-done, 0)) / rate * float64(time.Second)))
	}
	return fmt.Sprintf("%-10s %3d%% %s%s %s/%s %s", stage, int(part*100), green(strings.Repeat("█", full)),
		grey(strings.Repeat("░", width-full)), size(done), size(total),
		grey(fmt.Sprintf("[%s<%s, %s/s]", clock(took), left, size(int64(rate)))))
}
