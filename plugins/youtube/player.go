package youtube

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dlclark/regexp2/v2"
	"github.com/dop251/goja"
)

func rx(expr string) *regexp2.Regexp {
	re := regexp2.MustCompile("(?s)" + expr)
	re.MatchTimeout = 5 * time.Second
	return re
}

func firstGroup(re *regexp2.Regexp, src string, group int) string {
	m, err := re.FindStringMatch(src)
	if err != nil || m == nil {
		return ""
	}
	if g := m.GroupByNumber(group); g != nil {
		return g.String()
	}
	return ""
}

var sigNameRes = []*regexp2.Regexp{
	rx(`([a-zA-Z0-9_$]+)&&\(\1\s*=\s*([a-zA-Z0-9_$]{2,})\(decodeURIComponent\(\1\)\)`),
	rx(`"signature"\s*,\s*([\$\w]+)\([\$\w\.]+\s*\)\s*\)(\s*\)\s*){0,};`),
	rx(`(?:^|[^a-zA-Z0-9_$])([a-zA-Z0-9_$]{2})\s*=\s*function\((\w+)\)\{\s*\2=\s*\2\.split\(""\)`),
	rx(`([a-zA-Z0-9_$]+)\s*=\s*function\((\w+)\)\{\s*\2=\s*\2\.split\(""\)`),
	rx(`([a-zA-Z0-9_$]+)\s*=\s*function\((\w+)\)\{\s*\2=\s*\2\.split\((""|\w+\[\d+\])\)`),
	rx(`([a-zA-Z0-9_$]+)\s*=\s*function\((\w+)\)\{[^=]+=\s*\2\.split\((""|\w+\[\d+\]|\2\.)`),
}

var sigNameGroups = []int{2, 1, 1, 1, 1, 1}

var nsigRes = []*regexp2.Regexp{
	rx(`(?s)[;\n](?:function\s+|(?:var\s+)?)([a-zA-Z0-9_$]+)\s*(?:|=\s*function\s*)\(([a-zA-Z0-9_$]+)\)\s*\{(?:(?![a-zA-Z0-9_$]+=function).)+\}\s*catch\(\s*[a-zA-Z0-9_$]+\s*\)\s*\{\s*return\s+[a-zA-Z0-9_$]+\[\d+\]\s*\+\s*\2\s*\}\s*return\s+[^\}]+\}[;\n]`),
	rx(`(?s)[;\n](?:function\s+|(?:var\s+)?)([a-zA-Z0-9_$]+)\s*(?:|=\s*function\s*)\(([a-zA-Z0-9_$]+)\)\s*\{(?:(?!\}[;\n]).)+\}\s*catch\(\s*[a-zA-Z0-9_$]+\s*\)\s*\{\s*return\s+[a-zA-Z0-9_$]+\[\d+\]\s*\+\s*\2\s*\}\s*return\s+[^}]+\}[;\n]`),
}

var nsigAnonRes = []*regexp2.Regexp{
	rx(`(=function\((\w+)\)\{var \w+\s*=\s*\2\.split\(\2\.slice\(0,0\)\),\w+\s*=\s*\[.*?\};)\n`),
	rx(`(=function\(a\)\{var b=a\.split\(a\.slice\(0,0\)\),c=\[.*?\};)\n`),
	rx(`(=function\(a\)\{var b=String\.prototype\.split\.call\(a,\(""\,""\)\),c=\[.*?\};)\n`),
	rx(`(=function\(a\)\{var b=String\.prototype\.split\.call\(a,""\),c=\[.*?\};)\n`),
	rx(`(=function\(a\)\{var b=a\.split\(""\),c=\[.*?\};)\n`),
}

var (
	undefinedRe = regexp.MustCompile(`ReferenceError:\s*([\w$]+) is not defined`)
	guardRe     = rx(`if\s*\(typeof\s*[^=]*\s*===\s*(?:"undefined"|[^\[\(\) ]+\[\d+\])\)\s*return\s*(\w+)\s*;`)
	objRe       = rx(`([\w\d\$]+)\.([\w\d]{2})\(`)
	callTarget  = regexp.MustCompile(`^[^\n]*=\s*function`)
)

type player struct {
	src string

	mu       sync.Mutex
	sigProg  string
	sigName  string
	nsigProg string
	nsigName string
	extra    map[string]string
	results  map[string]string
}

func newPlayer(src string) *player {
	return &player{src: src, extra: map[string]string{}, results: map[string]string{}}
}

func (p *player) sigFunction() (name, program string, err error) {
	for i, re := range sigNameRes {
		name = firstGroup(re, p.src, sigNameGroups[i])
		if name != "" {
			break
		}
	}
	if name == "" {
		return "", "", errors.New("the signature function is not in this player")
	}
	fn := rx(`(?s)(?<!\.)` + regexp.QuoteMeta(name) + `\s*=\s*function\(([^)]+)\)\{(.+?return.*?)\};`)
	m, e := fn.FindStringMatch(p.src)
	if e != nil || m == nil {
		return "", "", errors.New("the signature function body is not in this player")
	}
	all := m.String()
	body := m.GroupByNumber(2).String()
	if obj := firstGroup(objRe, body, 1); obj != "" {
		def := firstGroup(rx(`(?s)(var `+regexp.QuoteMeta(obj)+`=\{.*?\}\};)`), p.src, 1)
		if def == "" {
			return "", "", errors.New("the signature helper object is not in this player")
		}
		all += def
	}
	return name, all + ";", nil
}

func (p *player) nsigFunction() (name, program string, err error) {
	var text string
	for _, re := range nsigRes {
		m, e := re.FindStringMatch(p.src)
		if e == nil && m != nil {
			name = m.GroupByNumber(1).String()
			text = strings.Trim(m.String(), ";\n")
			break
		}
	}
	if text == "" {
		for _, re := range nsigAnonRes {
			if t := firstGroup(re, p.src, 1); t != "" {
				name = "calculate"
				text = "var calculate" + t
				break
			}
		}
	}
	if text == "" {
		return "", "", errors.New("the throttling function is not in this player")
	}
	if !callTarget.MatchString(text) && !strings.HasPrefix(text, "function") {
		text = "var " + text
	}
	if rep, err := guardRe.Replace(text, "", -1, -1); err == nil {
		text = rep
	}
	if strings.HasPrefix(text, "function") {
		text = "var " + name + "=" + text
	}
	return name, text, nil
}

func (p *player) run(program, call, input string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for attempt := 0; attempt < 12; attempt++ {
		vm := goja.New()
		timer := time.AfterFunc(5*time.Second, func() { vm.Interrupt("timeout") })
		for _, code := range p.extra {
			if _, err := vm.RunString(code); err != nil {
				timer.Stop()
				return "", err
			}
		}
		v, err := vm.RunString(program + "\n" + call + "(" + quote(input) + ")")
		timer.Stop()
		if err == nil {
			return v.String(), nil
		}
		m := undefinedRe.FindStringSubmatch(err.Error())
		if m == nil {
			return "", err
		}
		if _, seen := p.extra[m[1]]; seen {
			return "", err
		}
		def := firstGroup(rx(`(?s)(var\s*`+regexp.QuoteMeta(m[1])+`.*?;)[\s\r\n]*\w+\s*=\s*function`), p.src, 1)
		if split := firstGroup(rx(`(.+\.split\("[^"]+"\))\s*,`), def, 1); split != "" && strings.Contains(def, "split(") {
			def = split + ";"
		} else if arr := firstGroup(rx(`(.+"\s*\])\s*,`), def, 1); arr != "" {
			def = arr + ";"
		}
		if def == "" {
			return "", fmt.Errorf("the player needs %s, which was not found", m[1])
		}
		p.extra[m[1]] = def
	}
	return "", errors.New("the player script needs too many helpers")
}

func quote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`)
	return `"` + r.Replace(s) + `"`
}

func (p *player) Signature(sig string) (string, error) {
	if p.sigProg == "" {
		name, prog, err := p.sigFunction()
		if err != nil {
			return "", err
		}
		p.sigName, p.sigProg = name, prog
	}
	out, err := p.run(p.sigProg, p.sigName, sig)
	if err != nil {
		return "", err
	}
	if out == "" || out == sig {
		return "", errors.New("the signature function returned nothing useful")
	}
	return out, nil
}

func (p *player) Throttle(n string) (string, error) {
	p.mu.Lock()
	if v, ok := p.results[n]; ok {
		p.mu.Unlock()
		return v, nil
	}
	p.mu.Unlock()
	if p.nsigProg == "" {
		name, prog, err := p.nsigFunction()
		if err != nil {
			return "", err
		}
		p.nsigName, p.nsigProg = name, prog
	}
	out, err := p.run(p.nsigProg, p.nsigName, n)
	if err != nil {
		return "", err
	}
	if out == "" || out == n || strings.HasPrefix(out, "enhanced_except") {
		return "", errors.New("the throttling function returned nothing useful")
	}
	p.mu.Lock()
	p.results[n] = out
	p.mu.Unlock()
	return out, nil
}
