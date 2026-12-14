package goldengate

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestIPSWBridgeServerRoutesAndRange(t *testing.T) {
	tmp := t.TempDir()
	srcFile := filepath.Join(tmp, "sample.bin")
	if err := os.WriteFile(srcFile, []byte("0123456789abcdef"), 0o644); err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		_, _ = w.Write([]byte("proxied-payload"))
	}))
	defer upstream.Close()

	var mu sync.Mutex
	var gotPct int
	var gotMsg string
	uploadDest := filepath.Join(tmp, "out", "gg-oc.tar.gz")

	srv, err := startIPSWBridgeServer(
		map[string]string{"/source.ipsw": srcFile},
		map[string][]byte{"/bootstrap.sh": []byte("#!/bin/bash\necho ok\n")},
		map[string]string{"deadbeef": upstream.URL + "/item"},
		uploadDest,
		func(pct int, msg string) {
			mu.Lock()
			gotPct = pct
			gotMsg = msg
			mu.Unlock()
		},
	)
	if err != nil {
		t.Fatalf("startIPSWBridgeServer: %v", err)
	}
	defer srv.Close()

	base := fmt.Sprintf("http://127.0.0.1:%d", srv.port)
	c := newDownloadClient()

	// 1. Byte-range request on /source.ipsw
	req, _ := http.NewRequest(http.MethodGet, base+"/source.ipsw", nil)
	req.Header.Set("Range", "bytes=4-7")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != "4567" {
		t.Fatalf("range response = (%d, %q), want (206, %q)", resp.StatusCode, string(body), "4567")
	}

	// 2. Memory route /bootstrap.sh
	resp, err = c.Get(base + "/bootstrap.sh")
	if err != nil {
		t.Fatal(err)
	}
	memBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(memBody) != "#!/bin/bash\necho ok\n" {
		t.Fatalf("bootstrap = %q", string(memBody))
	}

	// 3. Proxy SHA route
	resp, err = c.Get(base + "/sha256/DEADBEEF")
	if err != nil {
		t.Fatal(err)
	}
	pBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(pBody) != "proxied-payload" {
		t.Fatalf("proxied = %q", string(pBody))
	}

	// 4. Progress & upload-oc
	resp, err = c.Post(base+"/progress", "application/json", bytes.NewBufferString(`{"pct":55,"message":"working"}`))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /progress failed: %v / %v", err, resp)
	}
	resp.Body.Close()
	mu.Lock()
	if gotPct != 55 || gotMsg != "working" {
		t.Fatalf("progress = (%d, %q)", gotPct, gotMsg)
	}
	mu.Unlock()

	resp, err = c.Post(base+"/upload-oc", "application/gzip", bytes.NewBufferString("tarball-bytes"))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /upload-oc failed: %v", err)
	}
	resp.Body.Close()
	select {
	case <-srv.uploadCh:
	default:
		t.Fatal("expected uploadCh closed after POST /upload-oc")
	}
	gotUpload, err := os.ReadFile(uploadDest)
	if err != nil || string(gotUpload) != "tarball-bytes" {
		t.Fatalf("uploaded file = (%q, %v)", string(gotUpload), err)
	}
}
