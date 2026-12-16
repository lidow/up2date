package app

import (
	"archive/tar"
	"compress/gzip"
	"debug/macho"
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// libRef is one Homebrew library a keg links: the formula that owns it and the path inside its keg.
type libRef struct {
	Formula string
	Path    string
}

// holdForDependents keeps a formula back when its new version no longer has a library that a held
// outdated formula links: brew would neither upgrade that dependent nor repair it.
// A new hold can block further formulae; their kegs are then checked the same way.
func (a *app) holdForDependents(items []Item, deps map[string][]string, pending, ok map[string]bool) {
	if a.kegLinks == nil || a.bottleFiles == nil {
		return
	}
	short := func(n string) string { return n[strings.LastIndex(n, "/")+1:] }
	hold := func(it *Item, reason string) {
		it.Target, it.TargetPublished, it.Action, it.Reason = "", time.Time{}, "hold", reason
	}
	type bottle struct {
		files map[string]bool
		known bool
	}
	links := map[string][]libRef{}
	scanned := map[string]bool{}
	bottles := map[string]bottle{}
	for changed := true; changed; {
		changed = false
		up := map[string]*Item{}
		for i := range items {
			if items[i].Source == "brew" && items[i].Action == "upgrade" {
				up[short(items[i].Name)] = &items[i]
			}
		}
		if len(up) == 0 {
			return
		}
		for i := range items {
			if items[i].Source != "brew" || items[i].Action != "hold" {
				continue
			}
			held := short(items[i].Name)
			if !scanned[held] {
				scanned[held], links[held] = true, a.kegLinks(held)
			}
			for _, ref := range links[held] {
				f := up[ref.Formula]
				if f == nil {
					continue
				}
				b, seen := bottles[ref.Formula]
				if !seen {
					b.files, b.known = a.bottleFiles(f.Name)
					bottles[ref.Formula] = b
				}
				switch {
				case !b.known:
					hold(f, fmt.Sprintf("held %s links %s; the new version could not be inspected", held, ref.Path))
				case !b.files[ref.Path]:
					hold(f, fmt.Sprintf("would break held %s: %s is gone in %s", held, ref.Path, f.Latest))
				default:
					continue
				}
				ok[ref.Formula] = false
				delete(up, ref.Formula)
				changed = true
			}
		}
		if !changed {
			return
		}
		for _, it := range up {
			if blocker := blockingDep(short(it.Name), deps, pending, ok); blocker != "" {
				hold(it, "waits on dependency "+blocker)
			}
		}
	}
}

// brewPrefix is Homebrew's prefix (/opt/homebrew on Apple silicon).
func (a *app) brewPrefix() string {
	if a.prefix == "" {
		a.prefix = "/opt/homebrew"
		if out, code, err := a.runner.Run("brew", "--prefix"); err == nil && code == 0 && strings.TrimSpace(out) != "" {
			a.prefix = strings.TrimSpace(out)
		}
	}
	return a.prefix
}

// machoLinks reads the Mach-O files in the installed keg of a formula and returns the libraries of
// other formulae they load through <prefix>/opt/<name>/. (brew linkage reports the same, but it is a
// developer command and switches Homebrew's developer mode on.)
func (a *app) machoLinks(formula string) []libRef {
	opt := filepath.Join(a.brewPrefix(), "opt") + "/"
	keg, err := filepath.EvalSymlinks(opt + formula)
	if err != nil {
		return nil
	}
	owner := map[string]string{} // opt name (may be an alias) → formula
	seen := map[libRef]bool{}
	var refs []libRef
	_ = filepath.WalkDir(keg, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		for _, lib := range importedLibraries(path) {
			rest, found := strings.CutPrefix(lib, opt)
			name, rel, cut := strings.Cut(rest, "/")
			if !found || !cut {
				continue
			}
			if _, done := owner[name]; !done {
				owner[name] = name
				if resolved, err := filepath.EvalSymlinks(opt + name); err == nil {
					owner[name] = filepath.Base(filepath.Dir(resolved))
				}
			}
			ref := libRef{owner[name], rel}
			if ref.Formula != formula && !seen[ref] {
				seen[ref] = true
				refs = append(refs, ref)
			}
		}
		return nil
	})
	return refs
}

// importedLibraries returns the dylibs a Mach-O file loads; nil for any other file.
func importedLibraries(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return nil
	}
	switch binary.BigEndian.Uint32(magic[:]) {
	case macho.Magic32, macho.Magic64, 0xcefaedfe, 0xcffaedfe:
		if m, err := macho.NewFile(f); err == nil {
			libs, _ := m.ImportedLibraries()
			return libs
		}
	case macho.MagicFat:
		if fat, err := macho.NewFatFile(f); err == nil && len(fat.Arches) > 0 {
			libs, _ := fat.Arches[0].ImportedLibraries()
			return libs
		}
	}
	return nil
}

// fetchedBottleFiles downloads the bottle of the current version into Homebrew's cache (brew upgrade
// reuses it) and lists the paths inside its keg. false: no bottle, or it could not be read.
func (a *app) fetchedBottleFiles(name string) (map[string]bool, bool) {
	if _, code, err := a.runner.Run("brew", "fetch", "--formula", name); err != nil || code != 0 {
		return nil, false
	}
	out, code, err := a.runner.Run("brew", "--cache", "--formula", name)
	if err != nil || code != 0 {
		return nil, false
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	path := strings.TrimSpace(lines[len(lines)-1])
	if !strings.Contains(filepath.Base(path), ".bottle.") {
		return nil, false
	}
	return bottleListing(path)
}

// bottleListing lists a bottle (<name>/<version>/<path> in a gzipped tar) as paths inside the keg.
func bottleListing(path string) (map[string]bool, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, false
	}
	files := map[string]bool{}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, false
		}
		if parts := strings.SplitN(strings.TrimPrefix(h.Name, "./"), "/", 3); len(parts) == 3 && parts[2] != "" {
			files[strings.TrimSuffix(parts[2], "/")] = true
		}
	}
	return files, len(files) > 0
}
