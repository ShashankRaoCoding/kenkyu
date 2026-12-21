package flow

import (
	"encoding/json"
	"net/http"
	"time"
)

// Running reports whether a kenryu is there to use, without starting one:
// one kenrei started, or one already running on kenryu's port.
func (r *Runtime) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inUse.own != nil {
		return true
	}
	in := r.probe()
	if in == nil || r.usable(in) != nil {
		r.inUse = connection{}
		return false
	}
	if r.inUse.base == nil {
		r.adopt(in)
	}
	return true
}

// info is what a kenryu says of itself at /api/info.
type info struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Kenrei  int    `json:"kenkyu"` // kenryu's field name: keep "kenkyu" until kenryu renames it
	Folder  string `json:"folder"`
}

// probe asks whatever listens on kenryu's port who it is.
func (r *Runtime) probe() *info {
	c := http.Client{Timeout: 2 * time.Second}
	res, err := c.Get(r.Address() + "api/info")
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var in info
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&in) != nil || in.Name != "kenryu" {
		return &info{} // something else, or a kenryu too old to say
	}
	return &in
}
