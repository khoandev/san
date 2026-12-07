package chat

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/genai-io/san/internal/resource"
)

// The link resolver is process-wide because the renderer has no host state: a
// host installs one when the workspace or session changes, and every render
// applies it to the OSC 8 targets it emits.
var (
	linkMu       sync.RWMutex
	linkResolver func(href string) string
	// linkEpoch advances on every resolver install, so a render cache keyed on
	// it never serves a target resolved against a stale workspace or session.
	linkEpoch uint64
)

// SetLinkResolver installs the function that maps a Markdown link target to the
// URL the terminal should open. A nil resolver leaves every target unchanged.
func SetLinkResolver(resolve func(href string) string) {
	linkMu.Lock()
	defer linkMu.Unlock()
	linkResolver = resolve
	linkEpoch++
}

func currentLinkResolver() func(string) string {
	linkMu.RLock()
	defer linkMu.RUnlock()
	return linkResolver
}

// resolverEpoch returns the current resolver generation.
func resolverEpoch() uint64 {
	linkMu.RLock()
	defer linkMu.RUnlock()
	return linkEpoch
}

// renderCacheKey scopes a cached render to the resolver generation, so a
// resolver change cannot serve targets resolved against a stale workspace.
func renderCacheKey(content string) string {
	return strconv.FormatUint(resolverEpoch(), 10) + "\x00" + content
}

// ResolveHref maps a Markdown link target to a URL the terminal can open. Web,
// mail, in-page, and protocol-relative targets are left alone; a registered
// resource scheme resolves to the file that backs it; anything else is a path
// resolved against the context's working directory and returned as a file URL
// when it exists.
func ResolveHref(ctx context.Context, href string) string {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(href, "//") {
		return href
	}
	t := resource.Parse(href)
	switch t.Scheme {
	case "http", "https", "mailto":
		return href
	case resource.FileScheme:
		path := t.Path
		if !filepath.IsAbs(path) {
			cwd := resource.CWD(ctx)
			if cwd == "" {
				return href
			}
			path = filepath.Join(cwd, path)
		}
		if _, err := os.Stat(path); err != nil {
			return href
		}
		return fileURI(path)
	}
	if _, ok := resource.Default().Handler(t.Scheme); !ok {
		return href
	}
	path, ok := resource.Default().Locate(ctx, href)
	if !ok {
		return href
	}
	return fileURI(path)
}

// fileURI renders an absolute path as a file:// URL the terminal can open.
func fileURI(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: resource.FileScheme, Path: path}).String()
}

// resolveLinkTargets rewrites every OSC 8 hyperlink target in rendered output
// through the installed resolver. Only the target inside the escape changes:
// the visible text and every other byte stay as rendered.
func resolveLinkTargets(rendered string) string {
	resolve := currentLinkResolver()
	if resolve == nil || !strings.Contains(rendered, "\x1b]8;") {
		return rendered
	}
	var out strings.Builder
	out.Grow(len(rendered))
	rest := rendered
	for {
		start := strings.Index(rest, "\x1b]8;")
		if start < 0 {
			out.WriteString(rest)
			return out.String()
		}
		out.WriteString(rest[:start+len("\x1b]8;")])
		rest = rest[start+len("\x1b]8;"):]
		// The OSC 8 payload is "<params>;<uri>", ended by BEL or ST.
		paramsEnd := strings.IndexByte(rest, ';')
		if paramsEnd < 0 {
			out.WriteString(rest)
			return out.String()
		}
		out.WriteString(rest[:paramsEnd+1])
		rest = rest[paramsEnd+1:]
		end, termLen := osc8End(rest)
		if end < 0 {
			out.WriteString(rest)
			return out.String()
		}
		target := rest[:end]
		if target != "" {
			target = resolve(target)
		}
		out.WriteString(target)
		out.WriteString(rest[end : end+termLen])
		rest = rest[end+termLen:]
	}
}

// osc8End finds the terminator of an OSC 8 payload: BEL, or the ST pair ESC
// backslash. It returns the terminator's offset and length, or -1.
func osc8End(s string) (index, length int) {
	bel := strings.IndexByte(s, '\a')
	st := strings.Index(s, "\x1b\\")
	switch {
	case bel < 0 && st < 0:
		return -1, 0
	case st < 0 || bel >= 0 && bel < st:
		return bel, 1
	default:
		return st, len("\x1b\\")
	}
}
