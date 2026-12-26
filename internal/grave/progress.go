package grave

import "io"

// Progress is told what is happening. total is 0 when it isn't known.
type Progress func(stage string, done, total int64)

// meter counts bytes through one stage. A nil meter does nothing.
type meter struct {
	fn          Progress
	stage       string
	done, total int64
}

func (s *Store) stage(name string, total int64) *meter {
	if s.Progress == nil {
		return nil
	}
	s.Progress(name, 0, total)
	return &meter{fn: s.Progress, stage: name, total: total}
}

func (m *meter) Write(b []byte) (int, error) {
	m.done += int64(len(b))
	m.fn(m.stage, m.done, m.total)
	return len(b), nil
}

func (m *meter) reader(r io.Reader) io.Reader {
	if m == nil {
		return r
	}
	return io.TeeReader(r, m)
}
