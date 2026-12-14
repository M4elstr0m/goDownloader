package i18nkeys

import (
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
)

var patterns = []*regexp.Regexp{
	regexp.MustCompile(`<[a-zA-Z][^<>]*>([^<>{}$]+)</?`),
	regexp.MustCompile(`</[a-zA-Z0-9]+>([^<>{}$]+)<`),
	regexp.MustCompile(`\b(?:title|placeholder|aria-label)="([^"$<>]+)"`),
	regexp.MustCompile(`\blabel: "([^"]+)"`),
	regexp.MustCompile(`^\s*\["[a-z0-9-]+", "[a-z0-9-]+", "([^"]+)"`),
	regexp.MustCompile(`\["[A-Za-z0-9-]+", "([^"]+)"\]`),
	regexp.MustCompile(`\["[a-z0-9-]+", "[a-z0-9-]+", "([^"]+)"\]`),
	regexp.MustCompile(`\["[a-z0-9-]+", "([^"]+)", \d+\]`),
	regexp.MustCompile(`\$\{icon\([^)]*\)\}([^<>{}$]+)<`),
	regexp.MustCompile(`\bt\("([^"]+)"`),
	regexp.MustCompile(`return "([A-Z][^"]+)";`),
	regexp.MustCompile(`\["([A-Z][^"]*)", (?:\(\)|async|\(|set\(|call)`),
	regexp.MustCompile(`\["([A-Z][^"]+)", "[a-z]+", (?:true|false)`),
	regexp.MustCompile(`\bmark\("[a-z]+", "([^"]+)"`),
	regexp.MustCompile(`\bpromptDialog\("([^"]+)", "([^"]+)"`),
	regexp.MustCompile(`\["(File|Settings|Tools|Help)", "(Settings|Tools|Help)"`),
}

var wordy = regexp.MustCompile(`[A-Za-z]{2}`)

func keep(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || !wordy.MatchString(s) || strings.ContainsAny(s, "=;`\"") || strings.HasPrefix(s, "/") {
		return "", false
	}
	if !strings.Contains(s, " ") && s[0] >= 'a' && s[0] <= 'z' {
		return "", false
	}
	return s, true
}

func Extract(frontend fs.FS) ([]string, error) {
	seen := map[string]bool{}
	err := fs.WalkDir(frontend, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := path.Ext(p)
		if ext != ".js" && ext != ".html" || strings.HasPrefix(p, "locales/") || strings.HasPrefix(p, "themes/") {
			return nil
		}
		b, err := fs.ReadFile(frontend, p)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(b), "\n") {
			for _, re := range patterns {
				for _, m := range re.FindAllStringSubmatch(line, -1) {
					for _, g := range m[1:] {
						if k, ok := keep(g); ok {
							seen[k] = true
						}
					}
				}
			}
		}
		return nil
	})
	for _, k := range []string{"File", "Settings", "Tools", "Help"} {
		seen[k] = true
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys, err
}
