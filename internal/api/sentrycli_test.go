package api

import (
	"bytes"
	"compress/gzip"
	"crypto/sha1" //nolint:gosec // sentry-cli's checksums
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"testing"
)

type cli struct {
	t     *testing.T
	e     *env
	owner *client
	token string
}

func (c *cli) do(method, path string, body []byte, contentType string) (int, map[string]any) {
	c.t.Helper()
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.e.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (c *cli) assemble(body map[string]any) (int, map[string]any) {
	c.t.Helper()
	b, _ := json.Marshal(body)
	return c.do(http.MethodPost, "/api/0/organizations/default/artifactbundle/assemble/", b, "application/json")
}

func multipartChunk(t *testing.T, field, name string, data []byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	w, err := mw.CreateFormFile(field, name)
	if err != nil {
		t.Fatal(err)
	}
	if field == "file_gzip" {
		zw := gzip.NewWriter(w)
		_, _ = zw.Write(data)
		_ = zw.Close()
	} else {
		_, _ = w.Write(data)
	}
	_ = mw.Close()
	return buf.Bytes(), mw.FormDataContentType()
}

func newCLI(t *testing.T) *cli {
	t.Helper()
	e := newEnv(t)
	owner := e.setUp()
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/projects", map[string]string{"name": "Web", "platform": "javascript"})
	var tok tokenJSON
	owner.expect(http.StatusCreated, "POST", "/api/v1/organizations/default/tokens", map[string]any{"name": "CI"}).decode(t, &tok)
	return &cli{t: t, e: e, owner: owner, token: tok.Token}
}

// TestSentryCLIUpload makes the requests sentry-cli makes to upload a bundle, in its order.
func TestSentryCLIUpload(t *testing.T) {
	for _, field := range []string{"file_gzip", "file"} {
		t.Run(field, func(t *testing.T) {
			c := newCLI(t)
			archive, err := os.ReadFile("../artifact/testdata/sentry-cli-2.zip")
			if err != nil {
				t.Fatal(err)
			}
			s := sha1.Sum(archive) //nolint:gosec // sentry-cli's checksums
			sum := hex.EncodeToString(s[:])

			status, org := c.do(http.MethodGet, "/api/0/organizations/default/", nil, "")
			if status != http.StatusOK || org["slug"] != "default" || org["links"].(map[string]any)["regionUrl"] != "http://tracelet.test" {
				t.Fatalf("organization = %d %v", status, org)
			}
			status, opts := c.do(http.MethodGet, "/api/0/organizations/default/chunk-upload/", nil, "")
			if status != http.StatusOK || opts["url"] != "http://tracelet.test/api/0/organizations/default/chunk-upload/" ||
				opts["hashAlgorithm"] != "sha1" {
				t.Fatalf("options = %d %v", status, opts)
			}

			req := map[string]any{"checksum": sum, "chunks": []string{sum}, "projects": []string{"web"}, "version": "1.0.0"}
			status, res := c.assemble(req)
			if status != http.StatusOK || res["state"] != "not_found" || len(res["missingChunks"].([]any)) != 1 {
				t.Fatalf("first assemble = %d %v", status, res)
			}
			body, ctype := multipartChunk(t, field, sum, archive)
			if status, res := c.do(http.MethodPost, "/api/0/organizations/default/chunk-upload/", body, ctype); status != http.StatusOK {
				t.Fatalf("chunk upload = %d %v", status, res)
			}
			status, res = c.assemble(req)
			if status != http.StatusOK || res["state"] != "ok" || len(res["missingChunks"].([]any)) != 0 {
				t.Fatalf("assemble = %d %v", status, res)
			}
			status, res = c.assemble(req)
			if status != http.StatusOK || res["state"] != "ok" {
				t.Fatalf("assemble again = %d %v", status, res)
			}
		})
	}
}

func TestSentryCLIErrors(t *testing.T) {
	c := newCLI(t)
	sum := strings.Repeat("a", 40)
	check := func(name string, status int, body map[string]any, want int, detail string) {
		t.Helper()
		got, _ := body["detail"].(string)
		if status != want || !strings.Contains(got, detail) {
			t.Errorf("%s = %d %v, want %d mentioning %q", name, status, body, want, detail)
		}
	}

	status, body := c.do(http.MethodPost, "/api/0/organizations/default/monitors/", []byte(`{"name":"1"}`), "application/json")
	check("unknown endpoint", status, body, http.StatusNotFound, "does not exist")
	status, body = c.do(http.MethodGet, "/api/0/organizations/default/members/", nil, "")
	check("unknown endpoint below the organization", status, body, http.StatusNotFound, "does not exist")
	status, body = c.do(http.MethodGet, "/api/0/organizations/elsewhere/chunk-upload/", nil, "")
	check("other organization", status, body, http.StatusNotFound, "does not exist")
	status, body = c.assemble(map[string]any{"checksum": sum, "chunks": []string{sum}, "projects": []string{"nope"}})
	check("unknown project", status, body, http.StatusBadRequest, `no project "nope"`)
	status, body = c.do(http.MethodPost, "/api/0/organizations/default/chunk-upload/", []byte("x"), "text/plain")
	check("not multipart", status, body, http.StatusBadRequest, "multipart")
	data, ctype := multipartChunk(t, "file", sum, []byte("not what the name says"))
	status, body = c.do(http.MethodPost, "/api/0/organizations/default/chunk-upload/", data, ctype)
	check("wrong checksum", status, body, http.StatusBadRequest, "does not match")
	status, body = c.assemble(map[string]any{"checksum": "x", "chunks": []string{sum}, "projects": []string{"web"}})
	if status != http.StatusOK || body["state"] != "error" || body["detail"] == "" {
		t.Errorf("bad assemble = %d %v", status, body)
	}

	c.token = ""
	status, body = c.do(http.MethodGet, "/api/0/organizations/default/chunk-upload/", nil, "")
	check("no token", status, body, http.StatusUnauthorized, "Bearer")
	c.token = "tracelet_e30_nope"
	status, body = c.do(http.MethodGet, "/api/0/organizations/default/chunk-upload/", nil, "")
	check("bad token", status, body, http.StatusUnauthorized, "not valid")
}
