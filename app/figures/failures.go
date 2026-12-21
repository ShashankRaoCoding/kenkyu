package figures

import "sync"

// failures remembers why a figure could not be drawn, for its caption.
type failures struct {
	mu  sync.Mutex
	why map[Ref]string
}

// set records err for a figure; a nil err clears it.
func (f *failures) set(ref Ref, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		delete(f.why, ref)
		return
	}
	if f.why == nil {
		f.why = map[Ref]string{}
	}
	f.why[ref] = err.Error()
}

func (f *failures) get(ref Ref) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.why[ref]
}
