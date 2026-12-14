package reconnect

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var ErrNotConfigured = errors.New("reconnect is not configured")

type Config struct {
	Mode       string
	Command    string
	DeviceURL  string
	IPCheckURL string
}

const (
	ModeOff     = "off"
	ModeUPnP    = "upnp"
	ModeCommand = "command"
)

type Result struct {
	OldIP string `json:"oldIp"`
	NewIP string `json:"newIp"`
	Took  string `json:"took"`
}

type Reconnector struct {
	HTTP          *http.Client
	SSDPAddr      string
	Settle        time.Duration
	Poll          time.Duration
	ChangeTimeout time.Duration
}

func New() *Reconnector {
	return &Reconnector{HTTP: &http.Client{Timeout: 15 * time.Second}, SSDPAddr: "239.255.255.250:1900", Settle: 3 * time.Second, Poll: 2 * time.Second, ChangeTimeout: 2 * time.Minute}
}

type service struct {
	Type       string `xml:"serviceType"`
	ControlURL string `xml:"controlURL"`
}

type device struct {
	Services []service `xml:"serviceList>service"`
	Devices  []device  `xml:"deviceList>device"`
}

type description struct {
	URLBase string `xml:"URLBase"`
	Device  device `xml:"device"`
}

func collect(d device, out *[]service) {
	*out = append(*out, d.Services...)
	for _, c := range d.Devices {
		collect(c, out)
	}
}

var wanService = regexp.MustCompile(`(?i)urn:schemas-upnp-org:service:WAN(?:IP|PPP)Connection:\d`)

type gateway struct {
	control string
	service string
}

func (r *Reconnector) discoverLocation(ctx context.Context) (string, error) {
	addr, err := net.ResolveUDPAddr("udp4", r.SSDPAddr)
	if err != nil {
		return "", err
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return "", err
	}
	defer conn.Close()
	msg := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\n\r\n"
	if _, err := conn.WriteToUDP([]byte(msg), addr); err != nil {
		return "", err
	}
	deadline := time.Now().Add(4 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	conn.SetReadDeadline(deadline)
	buf := make([]byte, 4096)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			return "", errors.New("no UPnP router answered, is UPnP enabled on it?")
		}
		for _, line := range strings.Split(string(buf[:n]), "\r\n") {
			if len(line) > 9 && strings.EqualFold(line[:9], "location:") {
				return strings.TrimSpace(line[9:]), nil
			}
		}
	}
}

func checkLANLocation(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("the router address is not an http address")
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !(ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return nil, fmt.Errorf("refusing router address %q: it is not on the local network", u.Host)
	}
	return u, nil
}

func (r *Reconnector) gateway(ctx context.Context, location string) (*gateway, error) {
	var err error
	if location == "" {
		if location, err = r.discoverLocation(ctx); err != nil {
			return nil, err
		}
	}
	locURL, err := checkLANLocation(location)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return nil, err
	}
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var desc description
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&desc); err != nil {
		return nil, fmt.Errorf("unreadable router description: %w", err)
	}
	var all []service
	collect(desc.Device, &all)
	base := locURL
	if desc.URLBase != "" {
		if b, err := url.Parse(desc.URLBase); err == nil {
			base = b
		}
	}
	for _, s := range all {
		if wanService.MatchString(s.Type) {
			ctl, err := base.Parse(s.ControlURL)
			if err != nil || ctl.Host != locURL.Host {
				continue
			}
			return &gateway{control: ctl.String(), service: s.Type}, nil
		}
	}
	return nil, errors.New("the router has no WAN connection service")
}

func (r *Reconnector) soap(ctx context.Context, g *gateway, action, args string) (string, error) {
	body := fmt.Sprintf(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:%s xmlns:u="%s">%s</u:%s></s:Body></s:Envelope>`, action, html.EscapeString(g.service), args, action)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.control, bytes.NewReader([]byte(body)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", fmt.Sprintf(`"%s#%s"`, g.service, action))
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return string(out), fmt.Errorf("router refused %s: %s", action, resp.Status)
	}
	return string(out), nil
}

var externalIP = regexp.MustCompile(`<NewExternalIPAddress>([^<]*)</NewExternalIPAddress>`)

func (r *Reconnector) ip(ctx context.Context, cfg Config, g *gateway) (string, error) {
	if cfg.IPCheckURL != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.IPCheckURL, nil)
		if err != nil {
			return "", err
		}
		resp, err := r.HTTP.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return strings.TrimSpace(string(b)), nil
	}
	if g == nil {
		return "", nil
	}
	out, err := r.soap(ctx, g, "GetExternalIPAddress", "")
	if err != nil {
		return "", err
	}
	if m := externalIP.FindStringSubmatch(out); m != nil {
		return m[1], nil
	}
	return "", errors.New("the router did not report its external address")
}

func (r *Reconnector) waitForChange(ctx context.Context, cfg Config, g *gateway, old string) (string, error) {
	deadline := time.Now().Add(r.ChangeTimeout)
	var last string
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(r.Poll):
		}
		ip, err := r.ip(ctx, cfg, g)
		if err == nil && ip != "" {
			last = ip
			if ip != old && ip != "0.0.0.0" {
				return ip, nil
			}
		}
	}
	if last == old && old != "" {
		return last, errors.New("the connection was reset but the address did not change")
	}
	return last, errors.New("the connection did not come back in time")
}

func splitCommand(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	var quote rune
	started := false
	for _, ch := range s {
		switch {
		case quote != 0:
			if ch == quote {
				quote = 0
			} else {
				cur.WriteRune(ch)
			}
		case ch == '"' || ch == '\'':
			quote, started = ch, true
		case ch == ' ' || ch == '\t':
			if started || cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(ch)
		}
	}
	if quote != 0 {
		return nil, errors.New("unclosed quote in the command")
	}
	if started || cur.Len() > 0 {
		out = append(out, cur.String())
	}
	if len(out) == 0 {
		return nil, errors.New("the command is empty")
	}
	return out, nil
}

func (r *Reconnector) Reconnect(ctx context.Context, cfg Config) (Result, error) {
	start := time.Now()
	switch cfg.Mode {
	case ModeUPnP:
		g, err := r.gateway(ctx, cfg.DeviceURL)
		if err != nil {
			return Result{}, err
		}
		old, err := r.ip(ctx, cfg, g)
		if err != nil {
			return Result{}, fmt.Errorf("could not read the current address: %w", err)
		}
		if _, err := r.soap(ctx, g, "ForceTermination", ""); err != nil {
			if _, err2 := r.soap(ctx, g, "RequestConnection", ""); err2 != nil {
				return Result{OldIP: old}, fmt.Errorf("the router refused to reconnect: %w", err)
			}
		}
		select {
		case <-ctx.Done():
			return Result{OldIP: old}, ctx.Err()
		case <-time.After(r.Settle):
		}
		if _, err := r.soap(ctx, g, "RequestConnection", ""); err != nil {
			_ = err
		}
		ip, err := r.waitForChange(ctx, cfg, g, old)
		return Result{OldIP: old, NewIP: ip, Took: time.Since(start).Round(time.Second).String()}, err
	case ModeCommand:
		argv, err := splitCommand(cfg.Command)
		if err != nil {
			return Result{}, err
		}
		old, _ := r.ip(ctx, cfg, nil)
		cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(cctx, argv[0], argv[1:]...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return Result{OldIP: old}, fmt.Errorf("the command failed: %v: %s", err, strings.TrimSpace(string(out[:min(len(out), 300)])))
		}
		if cfg.IPCheckURL == "" {
			return Result{OldIP: old, Took: time.Since(start).Round(time.Second).String()}, nil
		}
		ip, err := r.waitForChange(ctx, cfg, nil, old)
		return Result{OldIP: old, NewIP: ip, Took: time.Since(start).Round(time.Second).String()}, err
	}
	return Result{}, ErrNotConfigured
}

func ValidateCommand(cfg Config) error {
	if cfg.Mode == ModeCommand && strings.TrimSpace(cfg.Command) != "" {
		_, err := splitCommand(cfg.Command)
		return err
	}
	return nil
}
