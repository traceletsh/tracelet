package otlp

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/traceletsh/tracelet/internal/ingest"
	"github.com/traceletsh/tracelet/internal/store"
)

// Register adds the OTLP/HTTP routes to mux. Logs and metrics are accepted and not kept yet, so
// exporters set up for every signal do not report failures or retry. Browsers may send too, the
// client key being public.
func (h *Handler) Register(mux *http.ServeMux) {
	for path, handle := range map[string]func(http.ResponseWriter, *http.Request, call) error{
		"/v1/traces":  h.traces,
		"/v1/logs":    h.discard,
		"/v1/metrics": h.discard,
	} {
		mux.Handle("POST "+path, h.serve(handle))
		mux.HandleFunc("OPTIONS "+path, preflight)
	}
}

func setCORS(h http.Header) {
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Expose-Headers", "Retry-After")
}

func preflight(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	setCORS(h)
	h.Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Content-Type, Content-Encoding, "+KeyHeader)
	h.Set("Access-Control-Max-Age", "3600")
	w.WriteHeader(http.StatusNoContent)
}

type call struct {
	key  store.IngestKey
	enc  encoding
	body []byte
}

func (h *Handler) serve(handle func(http.ResponseWriter, *http.Request, call) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setCORS(w.Header())
		enc, err := encodingOf(r.Header.Get("Content-Type"))
		if err == nil {
			if release, ok := h.Gate.Enter(r.Context()); ok {
				err = h.dispatch(w, r, enc, handle)
				release()
			} else {
				err = errBusy
			}
		}
		if err == nil {
			return
		}
		var e *exportError
		if errors.Is(err, errUnsupportedType) {
			e = fail(http.StatusUnsupportedMediaType, codes.InvalidArgument, "Content-Type must be application/x-protobuf or application/json.")
		} else {
			e = h.exportErrorOf(r.Context(), err)
		}
		if e == nil {
			return
		}
		if e.retryAfter > 0 {
			w.Header().Set("Retry-After", strconv.FormatInt(int64(max(e.retryAfter.Round(time.Second), time.Second)/time.Second), 10))
		}
		writeMessage(w, enc, e.status, status.New(e.code, e.message).Proto())
	})
}

func (h *Handler) dispatch(w http.ResponseWriter, r *http.Request, enc encoding, handle func(http.ResponseWriter, *http.Request, call) error) error {
	k, err := h.authorize(r.Context(), r.Header.Get(KeyHeader))
	if err != nil {
		return err
	}
	body, err := ingest.ReadBody(r, h.Limits.MaxCompressedSize, h.Limits.MaxDecompressedSize)
	switch {
	case errors.Is(err, ingest.ErrTooLarge):
		return fail(http.StatusRequestEntityTooLarge, codes.ResourceExhausted, "Request body is too large.")
	case errors.Is(err, ingest.ErrUnsupportedEncoding):
		return fail(http.StatusUnsupportedMediaType, codes.InvalidArgument, "Unsupported Content-Encoding.")
	case err != nil:
		return fail(http.StatusBadRequest, codes.InvalidArgument, "Request body could not be read.")
	}
	return handle(w, r, call{key: k, enc: enc, body: body})
}

func (h *Handler) traces(w http.ResponseWriter, r *http.Request, c call) error {
	req := &coltracepb.ExportTraceServiceRequest{}
	if err := decode(c.body, c.enc, req); err != nil {
		return fail(http.StatusBadRequest, codes.InvalidArgument, "Spans could not be read: "+err.Error())
	}
	partial, err := h.exportTraces(r.Context(), c.key, req.GetResourceSpans())
	if err != nil {
		return err
	}
	writeMessage(w, c.enc, http.StatusOK, &coltracepb.ExportTraceServiceResponse{PartialSuccess: partial})
	return nil
}

// discard answers as an empty export response does, which has the same bytes for every signal.
func (h *Handler) discard(w http.ResponseWriter, _ *http.Request, c call) error {
	writeMessage(w, c.enc, http.StatusOK, &coltracepb.ExportTraceServiceResponse{})
	return nil
}

func writeMessage(w http.ResponseWriter, enc encoding, code int, m proto.Message) {
	var b []byte
	if enc == encodingJSON {
		w.Header().Set("Content-Type", "application/json")
		b, _ = protojson.Marshal(m)
	} else {
		w.Header().Set("Content-Type", "application/x-protobuf")
		b, _ = proto.Marshal(m)
	}
	w.WriteHeader(code)
	_, _ = w.Write(b)
}
