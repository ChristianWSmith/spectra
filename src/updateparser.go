package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ChristianWSmith/spectra/internal/extract"
)

// demoinfocsModule is the parser module whose newest version the manual
// update check looks up. The lookup only reports: the bundled parser is
// pinned in go.mod and is never updated at runtime.
const demoinfocsModule = "github.com/markus-wa/demoinfocs-golang/v6"

// moduleLister returns the versions a Go module proxy lists for module.
// The HTTP lookup is injected through it so tests use a fake.
type moduleLister func(ctx context.Context, module string) ([]string, error)

// ParserNotice is the result of the demoinfocs version lookup. Outdated is
// set when a newer version than the bundled pin (prereleases included)
// exists. Error is set when the lookup failed.
type ParserNotice struct {
	Pinned   string `json:"pinned"`
	Latest   string `json:"latest,omitempty"`
	Outdated bool   `json:"outdated"`
	Error    string `json:"error,omitempty"`
}

// proxyLister lists versions from a Go module proxy (the /@v/list endpoint,
// one version per line). It does not use @latest, which skips prereleases.
type proxyLister struct {
	base   string
	client *http.Client
}

func newProxyLister(base string) proxyLister {
	return proxyLister{base: strings.TrimSuffix(base, "/"), client: &http.Client{Timeout: 15 * time.Second}}
}

func (p proxyLister) list(ctx context.Context, module string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/"+module+"/@v/list", nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("module proxy: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(body)), nil
}

// semVer is a parsed "vMAJOR.MINOR.PATCH[-prerelease][+build]" version.
// Build metadata is ignored: the semver spec orders by precedence only.
type semVer struct {
	core [3]int
	pre  []string
}

func parseSemVer(s string) (semVer, bool) {
	var v semVer
	if !strings.HasPrefix(s, "v") {
		return v, false
	}
	s = s[1:]
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		v.pre = strings.Split(s[i+1:], ".")
		for _, id := range v.pre {
			if id == "" {
				return v, false
			}
		}
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		if !isDigits(p) || (len(p) > 1 && p[0] == '0') {
			return v, false
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return v, false
		}
		v.core[i] = n
	}
	return v, true
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// compareSemVer orders two versions by semver precedence: -1, 0 or 1.
// A release outranks its prereleases; numeric prerelease identifiers compare
// as numbers and rank below alphanumeric ones; with an equal prefix, the
// longer prerelease ranks higher.
func compareSemVer(a, b semVer) int {
	for i := range a.core {
		if a.core[i] != b.core[i] {
			return sign(a.core[i] - b.core[i])
		}
	}
	switch {
	case len(a.pre) == 0 && len(b.pre) == 0:
		return 0
	case len(a.pre) == 0:
		return 1
	case len(b.pre) == 0:
		return -1
	}
	for i := 0; i < len(a.pre) && i < len(b.pre); i++ {
		x, y := a.pre[i], b.pre[i]
		xNum, yNum := isDigits(x), isDigits(y)
		switch {
		case xNum && yNum:
			xn, _ := strconv.Atoi(x)
			yn, _ := strconv.Atoi(y)
			if xn != yn {
				return sign(xn - yn)
			}
		case xNum:
			return -1
		case yNum:
			return 1
		case x != y:
			return strings.Compare(x, y)
		}
	}
	return sign(len(a.pre) - len(b.pre))
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

// latestVersion returns the highest valid version in list whose major
// matches pinned's, prereleases included. ok is false when there is none.
func latestVersion(list []string, pinned string) (string, bool) {
	pv, ok := parseSemVer(pinned)
	if !ok {
		return "", false
	}
	var best string
	var bestV semVer
	for _, s := range list {
		v, ok := parseSemVer(s)
		if !ok || v.core[0] != pv.core[0] {
			continue
		}
		if best == "" || compareSemVer(v, bestV) > 0 {
			best, bestV = s, v
		}
	}
	return best, best != ""
}

// parserNotice looks up the newest demoinfocs version and compares it with
// the bundled pin. A lookup failure is reported in the notice, not returned.
func (f *updateFlow) parserNotice(ctx context.Context) *ParserNotice {
	n := &ParserNotice{Pinned: extract.DemoinfocsVersion}
	list, err := f.parserLister(ctx, demoinfocsModule)
	if err != nil {
		slog.Info("parser version lookup failed", "error", err)
		n.Error = err.Error()
		return n
	}
	latest, ok := latestVersion(list, n.Pinned)
	if !ok {
		return n
	}
	lv, _ := parseSemVer(latest)
	pv, _ := parseSemVer(n.Pinned)
	if compareSemVer(lv, pv) > 0 {
		n.Latest = latest
		n.Outdated = true
	}
	return n
}

// checkParser runs the parser lookup and republishes the current state with
// the notice attached. The update phase itself is unchanged.
func (f *updateFlow) checkParser() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	n := f.parserNotice(ctx)
	f.mu.Lock()
	st := f.state
	st.Parser = n
	f.state = st
	f.mu.Unlock()
	f.emit(updateStateEvent, st)
}
