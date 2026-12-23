package cli

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/ShashankRaoCoding/kenrei/flow"
	"github.com/ShashankRaoCoding/kenrei/server"
	"github.com/ShashankRaoCoding/kenrei/stance"
	"github.com/ShashankRaoCoding/kenrei/ui"
)

// serveOptions is what the flags of plain "kenrei" ask for.
type serveOptions struct {
	db     string
	addr   string
	open   bool   // open the UI in a browser
	nodes  string // folder of Python functions for Flow
	kenryu kenryuOptions

	tenbin   string // command that runs tenbin
	noTenbin bool
}

type kenryuOptions struct {
	command string
	port    int
}

func parseServe(args []string) (serveOptions, error) {
	var o serveOptions
	fs, db := flags("serve")
	fs.StringVar(&o.addr, "addr", "127.0.0.1:8406", "listen address (use 127.0.0.1:0 for any free port)")
	fs.BoolVar(&o.open, "open", true, "open the UI in a browser")
	fs.StringVar(&o.nodes, "nodes", "", "folder of Python functions for Flow (default: $KENREI_NODES, else kenrei-nodes beside the library)")
	fs.StringVar(&o.kenryu.command, "kenryu", "", "command that runs kenryu (default: $KENREI_KENRYU, else kenryu, else python3 -m kenryu)")
	fs.IntVar(&o.kenryu.port, "kenryu-port", flow.DefaultPort, "port kenryu listens on; a kenryu already there is used")
	fs.StringVar(&o.tenbin, "tenbin", "", "command that runs tenbin (default: $KENREI_TENBIN, else the one kenrei installs, else tenbin)")
	fs.BoolVar(&o.noTenbin, "no-tenbin", false, "do without tenbin: no labels on suggestions, and no set-up page")
	if pos := parse(fs, args); len(pos) > 0 {
		return o, fmt.Errorf("unexpected argument %q: Kenrei has no CLI commands", pos[0])
	}
	o.db = *db
	o.nodes = nodesFolder(o.nodes, o.db)
	return o, nil
}

// nodesFolder is the folder for Flow's functions: the one asked for, else
// the environment's, else one beside the library.
func nodesFolder(asked, db string) string {
	if asked == "" {
		asked = getenv("KENREI_NODES", "KENSEN_NODES")
	}
	if asked == "" {
		dir := filepath.Dir(db)
		asked = existingOr(filepath.Join(dir, "kenrei-nodes"), filepath.Join(dir, "kensen-nodes"))
	}
	if abs, err := filepath.Abs(asked); err == nil {
		return abs
	}
	return asked
}

// Serve opens the library and serves the browser interface until stopped.
func Serve(args []string) error {
	o, err := parseServe(args)
	if err != nil {
		return err
	}
	s, err := server.New(o.addr)
	if err != nil {
		return err
	}
	st, err := open(o.db)
	if err != nil {
		s.Listener.Close()
		return err
	}
	defer st.Close()

	u, err := ui.New(st, s.Logger)
	if err != nil {
		return err
	}
	// Flow: the installed kenryu, on its own port. kenrei uses a kenryu
	// already running there, or starts one the first time a flow or a
	// figure needs it and stops it on exit.
	rt := &flow.Runtime{Command: o.kenryu.command, Port: o.kenryu.port, Nodes: o.nodes, Logger: s.Logger}
	defer rt.Stop()
	u.UseFlow(rt)
	// Labels on suggestions: tenbin, installed when the user agrees to it on
	// the set-up page, which every page waits behind until it has loaded.
	if !o.noTenbin {
		sr := stance.New(filepath.Join(dataDir(), "tenbin"), s.Logger)
		sr.Command = o.tenbin
		defer sr.Stop()
		sr.Begin()
		u.UseStance(sr)
	}
	u.Routes(s)

	s.Logger.Printf("kenrei: library %s, open %s", o.db, s.URL())
	if o.open {
		openURL(s.URL())
	}
	return s.Start()
}

func openURL(u string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", u)
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		c = exec.Command("xdg-open", u)
	}
	_ = c.Start()
}
