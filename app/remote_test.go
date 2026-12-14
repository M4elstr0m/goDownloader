package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func remoteReq(t *testing.T, method, url, token string, body any) (*http.Response, []byte) {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, url, rdr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	buf.ReadFrom(resp.Body)
	return resp, buf.Bytes()
}

func TestRemoteAPIRequiresATokenAndOffersSimpleEndpoints(t *testing.T) {
	_, svc := newAPI(t)
	if _, err := svc.UpdateSettings(map[string]any{"remoteApi": true, "remotePort": 0}); err == nil {
		t.Fatal("the remote API was enabled without a token")
	}
	token, err := svc.NewRemoteToken()
	if err != nil || len(token) < 40 {
		t.Fatalf("%q %v", token, err)
	}
	if got, _ := svc.secrets.Get(remoteSecretKey); strings.Contains(got, token) || got == "" {
		t.Fatal("the token itself must not be stored, only its hash")
	}
	if _, err := svc.UpdateSettings(map[string]any{"remoteApi": true, "remotePort": 39777}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.closeRemote)
	st := svc.RemoteStatus()
	if !st.Enabled || st.LAN || !strings.HasPrefix(st.Addr, "127.0.0.1:") {
		t.Fatalf("by default it only listens on this computer: %+v", st)
	}
	base := "http://" + st.Addr

	if resp, _ := remoteReq(t, "GET", base+"/api/v1/status", "", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: %d", resp.StatusCode)
	}
	if resp, _ := remoteReq(t, "GET", base+"/api/v1/status", "wrong", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", resp.StatusCode)
	}
	resp, body := remoteReq(t, "GET", base+"/api/v1/status", token, nil)
	var status v1Status
	json.Unmarshal(body, &status)
	if resp.StatusCode != 200 || status.Version != "test" {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	resp, body = remoteReq(t, "POST", base+"/api/v1/links", token, map[string]any{"urls": []string{"http://127.0.0.1:1/a.bin"}, "package": "Remote"})
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"Remote"`) {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	resp, body = remoteReq(t, "GET", base+"/api/v1/links", token, nil)
	if !strings.Contains(string(body), "a.bin") {
		t.Fatalf("%s", body)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	link, err := noFollow.Get(base + "/?token=" + token)
	if err != nil || link.StatusCode != http.StatusSeeOther || len(link.Cookies()) != 1 {
		t.Fatalf("the token link must sign the browser in: %v %v", err, link)
	}

	old := token
	token2, _ := svc.NewRemoteToken()
	if resp, _ := remoteReq(t, "GET", base+"/api/v1/status", old, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatal("the old token still works after a new one was made")
	}
	if resp, _ := remoteReq(t, "GET", base+"/api/v1/status", token2, nil); resp.StatusCode != 200 {
		t.Fatal("the new token does not work")
	}
	if _, err := svc.UpdateSettings(map[string]any{"remoteApi": false}); err != nil {
		t.Fatal(err)
	}
	if _, err := http.Get(base + "/api/v1/status"); err == nil {
		t.Fatal("the server kept listening after it was turned off")
	}
}
