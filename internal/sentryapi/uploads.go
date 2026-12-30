package sentryapi

import (
	"compress/gzip"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/traceletsh/tracelet/internal/artifact"
	"github.com/traceletsh/tracelet/internal/store"
)

// organization answers the lookup sentry-cli 4 and the bundler plugins make before
// their requests. Its links send them back to this server.
func (a *API) organization(w http.ResponseWriter, r *http.Request, t store.APIToken) error {
	slug, name, err := a.store.OrganizationName(r.Context(), t.OrganizationID)
	if err != nil {
		return err
	}
	base := strings.TrimSuffix(a.publicURL.String(), "/")
	writeJSON(w, http.StatusOK, map[string]any{
		"id":    strconv.FormatInt(t.OrganizationID, 10),
		"slug":  slug,
		"name":  name,
		"links": map[string]string{"organizationUrl": base, "regionUrl": base},
	})
	return nil
}

func (a *API) chunkUploadOptions(w http.ResponseWriter, r *http.Request, t store.APIToken) error {
	writeJSON(w, http.StatusOK, map[string]any{
		"url":              strings.TrimSuffix(a.publicURL.String(), "/") + "/api/0/organizations/" + t.OrgSlug + "/chunk-upload/",
		"chunkSize":        artifact.ChunkSize,
		"chunksPerRequest": artifact.ChunksPerRequest,
		"maxFileSize":      a.maxBundleSize,
		"maxRequestSize":   artifact.MaxRequestSize,
		"concurrency":      8,
		"hashAlgorithm":    "sha1",
		"compression":      []string{"gzip"},
		// sentry-cli 2 only uploads in chunks when release_files is offered; with artifact_bundles
		// also there, it sends bundles, the only kind accepted.
		"accept": []string{"release_files", "artifact_bundles", "artifact_bundles_v2"},
	})
	return nil
}

// uploadChunks takes one or more chunks as multipart files named by their SHA-1, raw in
// "file" fields or gzipped in "file_gzip" ones.
func (a *API) uploadChunks(w http.ResponseWriter, r *http.Request, t store.APIToken) error {
	if media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); media != "multipart/form-data" {
		return badRequest("Send chunks as multipart/form-data.")
	}
	r.Body = http.MaxBytesReader(w, r.Body, artifact.MaxRequestSize+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		return badRequest("Send chunks as multipart/form-data.")
	}
	for n := 0; ; n++ {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return badRequest("The upload could not be read: %v", err)
		}
		if n >= artifact.ChunksPerRequest {
			return badRequest("Send at most %d chunks per request.", artifact.ChunksPerRequest)
		}
		var body io.Reader = part
		switch part.FormName() {
		case "file":
		case "file_gzip":
			zr, err := gzip.NewReader(part)
			if err != nil {
				return badRequest("Chunk %s is not valid gzip.", part.FileName())
			}
			body = zr
		default:
			continue
		}
		data, err := io.ReadAll(io.LimitReader(body, artifact.ChunkSize+1))
		if err != nil {
			return badRequest("Chunk %s could not be read: %v", part.FileName(), err)
		}
		err = a.artifacts.SaveChunk(r.Context(), t.OrganizationID, part.FileName(), data)
		if uploadErr, ok := errors.AsType[*artifact.Error](err); ok {
			return badRequest("%s", uploadErr.Message)
		}
		if err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusOK)
	return nil
}

type assembleRequest struct {
	Checksum string   `json:"checksum"`
	Chunks   []string `json:"chunks"`
	Projects []string `json:"projects"`
	Version  string   `json:"version"`
	Dist     string   `json:"dist"`
}

func (a *API) assembleBundle(w http.ResponseWriter, r *http.Request, t store.APIToken) error {
	var req assembleRequest
	if err := decodeLenient(w, r, &req); err != nil {
		return err
	}
	ids := make([]int64, 0, len(req.Projects))
	for _, slug := range req.Projects {
		p, err := a.store.ProjectBySlug(r.Context(), t.OrganizationID, slug)
		if errors.Is(err, store.ErrNotFound) {
			return badRequest("There is no project %q in this organization.", slug)
		}
		if err != nil {
			return err
		}
		ids = append(ids, p.ID)
	}
	res, err := a.artifacts.Assemble(r.Context(), artifact.AssembleRequest{
		OrganizationID: t.OrganizationID,
		Checksum:       req.Checksum,
		Chunks:         req.Chunks,
		ProjectIDs:     ids,
		Release:        req.Version,
		Dist:           req.Dist,
		TokenID:        &t.ID,
	})
	if err != nil {
		return err
	}
	missing := res.Missing
	if missing == nil {
		missing = []string{}
	}
	out := map[string]any{"state": res.State, "missingChunks": missing}
	if res.Detail != "" {
		out["detail"] = res.Detail
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}
