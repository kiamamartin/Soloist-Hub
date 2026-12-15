package api

import (
	"bytes"
	"io/fs"
	"net/http"
	"net/netip"
	"time"
)

func (s *Server) getIndex(c *call) (any, error) {
	return nil, s.serveFile(c, "index.html", "no-cache")
}

// getAsset serves a built file. Its name contains a content hash, so it can be
// cached forever.
func (s *Server) getAsset(c *call) (any, error) {
	return nil, s.serveFile(c, "assets/"+c.r.PathValue("file"), "public, max-age=31536000, immutable")
}

func (s *Server) serveFile(c *call, name, cache string) error {
	if s.cfg.Dashboard == nil {
		return errNotFound
	}
	b, err := fs.ReadFile(s.cfg.Dashboard, name) // also rejects names like ".."
	if err != nil {
		return errNotFound
	}
	c.written = true
	c.w.Header().Set("Cache-Control", cache)
	http.ServeContent(c.w, c.r, name, time.Time{}, bytes.NewReader(b))
	return nil
}

// remoteHosts is the allowed hosts another device could use.
func (s *Server) remoteHosts() []string {
	out := []string{}
	for _, h := range s.cfg.Hosts {
		if ip, err := netip.ParseAddr(h); h != "localhost" && (err != nil || !ip.IsLoopback()) {
			out = append(out, h)
		}
	}
	return out
}
