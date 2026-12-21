package figures

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/ShashankRaoCoding/kenrei/internal/testlib"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// fake draws without Python. Changing key stands for editing a function's code.
type fake struct {
	key   string
	drawn int
	err   error
}

func (f *fake) Figure(context.Context, string, string, int) ([]byte, string, error) {
	if f.err != nil {
		return nil, "", f.err
	}
	f.drawn++
	return []byte{byte(f.drawn)}, f.key, nil
}
func (f *fake) Key(context.Context, string, string) (string, bool) { return f.key, true }
func (f *fake) Running() bool                                      { return true }

func TestFollowAndPin(t *testing.T) {
	ctx := context.Background()
	st := testlib.Open(t)
	id, _ := st.CreateFlow("QC")
	save := func(n string) {
		t.Helper()
		g := json.RawMessage(`{"nodes":[{"id":"1","type":"plots.volcano_plot","params":{"n":` + n + `}}]}`)
		if _, err := SaveGraph(st, id, g, nil); err != nil {
			t.Fatal(err)
		}
	}
	r := &fake{key: "a"}
	f := New(st, r)
	follow := Ref{Flow: id, Node: "1"}
	draw := func(ref Ref, wantPNG byte, wantStale bool) {
		t.Helper()
		fig, stale, err := f.Draw(ctx, ref)
		if len(fig.PNG) != 1 || fig.PNG[0] != wantPNG || stale != wantStale || (err != nil) != wantStale {
			t.Errorf("%+v: drawing %v, stale %v, %v; want drawing %d, stale %v", ref, fig.PNG, stale, err, wantPNG, wantStale)
		}
	}

	save("1")
	draw(follow, 1, false)
	draw(follow, 1, false) // nothing changed: kept
	r.key = "b"
	draw(follow, 2, false) // a function's code changed

	version, drawErr, err := f.Freeze(ctx, id, "1")
	if version != 1 || drawErr != nil || err != nil || r.drawn != 2 {
		t.Fatalf("freeze: version %d, %v, %v; %d drawings, want the one on hand reused", version, drawErr, err, r.drawn)
	}
	pinned := Ref{Flow: id, Version: 1, Node: "1"}

	save("2")
	draw(follow, 3, false)
	draw(pinned, 2, false)
	if s := f.Status(pinned); !s.Changed || s.Title != "Volcano plot" || s.Latest != 1 {
		t.Errorf("pinned status: %+v", s)
	}

	save("3")
	r.err = errors.New("boom")
	draw(follow, 3, true) // redrawing failed: the old figure, and why
	if s := f.Status(follow); !s.Stale || s.Error != "boom" {
		t.Errorf("stale status: %+v", s)
	}
	r.err = nil
	draw(follow, 4, false)
	if s := f.Status(follow); s.Stale || s.Error != "" {
		t.Errorf("status after redrawing: %+v", s)
	}
}

func TestDrawFailures(t *testing.T) {
	ctx := context.Background()
	st := testlib.Open(t)
	id, _ := st.CreateFlow("QC")
	if _, _, err := New(st, nil).Draw(ctx, Ref{Flow: id, Node: "1"}); err != ErrOff {
		t.Errorf("Flow off: %v", err)
	}
	for _, ref := range []Ref{{Flow: 99, Node: "1"}, {Flow: id, Node: "9"}, {Flow: id, Version: 4, Node: "1"}} {
		if _, stale, err := New(st, &fake{}).Draw(ctx, ref); stale || !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%+v: %v", ref, err)
		}
	}
}
