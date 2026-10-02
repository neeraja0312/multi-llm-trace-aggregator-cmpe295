// Package otlp is the OTLP/gRPC and OTLP/HTTP front door (contract 2: the
// OpenTelemetry spec, as-is). It decodes, calls ingest.Pipeline, and maps
// errors to the status codes the OTLP spec says exporters should retry on.
package otlp

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	_ "google.golang.org/grpc/encoding/gzip" // lets clients send gzip
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/receiver/internal/ingest"
)

// MaxRequestBytes caps one decoded request. OTLP exporters default to far less.
const MaxRequestBytes = 16 << 20

// ---- gRPC ----

type GRPCServer struct {
	coltracepb.UnimplementedTraceServiceServer
	P *ingest.Pipeline
}

func (s *GRPCServer) Export(ctx context.Context, req *coltracepb.ExportTraceServiceRequest) (*coltracepb.ExportTraceServiceResponse, error) {
	start := time.Now()
	md, _ := metadata.FromIncomingContext(ctx)
	key := ingest.APIKeyFromHeader(first(md, "authorization"), first(md, "x-clew-api-key"))

	res, err := s.P.Export(ctx, key, req, proto.Size(req), "grpc")
	code := codes.OK
	if err != nil {
		st := grpcStatus(err)
		code = st.Code()
		s.done(start, code)
		return nil, st.Err()
	}
	s.done(start, code)
	return response(res), nil
}

func (s *GRPCServer) done(start time.Time, c codes.Code) {
	s.P.Metrics.AckLatency.WithLabelValues("grpc").Observe(time.Since(start).Seconds())
	s.P.Metrics.Requests.WithLabelValues("grpc", c.String()).Inc()
}

func NewGRPC(p *ingest.Pipeline) *grpc.Server {
	g := grpc.NewServer(grpc.MaxRecvMsgSize(MaxRequestBytes))
	coltracepb.RegisterTraceServiceServer(g, &GRPCServer{P: p})
	return g
}

func grpcStatus(err error) *status.Status {
	var rej *ingest.RejectError
	if !errors.As(err, &rej) {
		return status.New(codes.Internal, err.Error())
	}
	var c codes.Code
	switch rej.Kind {
	case ingest.RejectUnauthenticated:
		c = codes.Unauthenticated
	case ingest.RejectRateLimited:
		c = codes.ResourceExhausted
	case ingest.RejectTooLarge:
		c = codes.InvalidArgument
	default:
		c = codes.Unavailable
	}
	st := status.New(c, rej.Err.Error())
	if rej.RetryAfter > 0 {
		// The OTLP spec: RESOURCE_EXHAUSTED is only retried if RetryInfo is present.
		if withInfo, err := st.WithDetails(&errdetails.RetryInfo{RetryDelay: durationpb.New(rej.RetryAfter)}); err == nil {
			return withInfo
		}
	}
	return st
}

func first(md metadata.MD, k string) string {
	if v := md.Get(k); len(v) > 0 {
		return v[0]
	}
	return ""
}

// ---- HTTP ----

type HTTPHandler struct {
	P *ingest.Pipeline
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	code := h.serve(w, r)
	h.P.Metrics.AckLatency.WithLabelValues("http").Observe(time.Since(start).Seconds())
	h.P.Metrics.Requests.WithLabelValues("http", strconv.Itoa(code)).Inc()
}

func (h *HTTPHandler) serve(w http.ResponseWriter, r *http.Request) int {
	if r.Method != http.MethodPost {
		return httpError(w, http.StatusMethodNotAllowed, "POST only", 0)
	}
	isJSON := strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")
	if !isJSON && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-protobuf") {
		return httpError(w, http.StatusUnsupportedMediaType, "want application/x-protobuf or application/json", 0)
	}

	body := io.Reader(http.MaxBytesReader(w, r.Body, MaxRequestBytes))
	if r.Header.Get("Content-Encoding") == "gzip" {
		gz, err := gzip.NewReader(body)
		if err != nil {
			return httpError(w, http.StatusBadRequest, "bad gzip body", 0)
		}
		defer gz.Close()
		body = io.LimitReader(gz, MaxRequestBytes+1)
	}
	raw, err := io.ReadAll(body)
	if err != nil {
		return httpError(w, http.StatusRequestEntityTooLarge, "body too large", 0)
	}
	if len(raw) > MaxRequestBytes {
		return httpError(w, http.StatusRequestEntityTooLarge, "body too large", 0)
	}

	req := &coltracepb.ExportTraceServiceRequest{}
	if isJSON {
		err = protojson.Unmarshal(raw, req)
	} else {
		err = proto.Unmarshal(raw, req)
	}
	if err != nil {
		return httpError(w, http.StatusBadRequest, "cannot decode OTLP: "+err.Error(), 0)
	}

	key := ingest.APIKeyFromHeader(r.Header.Get("Authorization"), r.Header.Get("X-Clew-Api-Key"))
	res, err := h.P.Export(r.Context(), key, req, len(raw), "http")
	if err != nil {
		code, retry := httpCode(err)
		return httpError(w, code, err.Error(), retry)
	}

	resp := response(res)
	var out []byte
	if isJSON {
		w.Header().Set("Content-Type", "application/json")
		out, _ = protojson.Marshal(resp)
	} else {
		w.Header().Set("Content-Type", "application/x-protobuf")
		out, _ = proto.Marshal(resp)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
	return http.StatusOK
}

func httpCode(err error) (int, time.Duration) {
	var rej *ingest.RejectError
	if !errors.As(err, &rej) {
		return http.StatusInternalServerError, 0
	}
	switch rej.Kind {
	case ingest.RejectUnauthenticated:
		return http.StatusUnauthorized, 0
	case ingest.RejectRateLimited:
		return http.StatusTooManyRequests, rej.RetryAfter
	case ingest.RejectTooLarge:
		return http.StatusRequestEntityTooLarge, 0
	default:
		return http.StatusServiceUnavailable, rej.RetryAfter
	}
}

func httpError(w http.ResponseWriter, code int, msg string, retry time.Duration) int {
	if retry > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
	}
	http.Error(w, msg, code)
	return code
}

// response fills OTLP partial_success when some spans had a bad trace id.
func response(res ingest.Result) *coltracepb.ExportTraceServiceResponse {
	resp := &coltracepb.ExportTraceServiceResponse{}
	if res.Rejected > 0 {
		resp.PartialSuccess = &coltracepb.ExportTracePartialSuccess{
			RejectedSpans: int64(res.Rejected),
			ErrorMessage:  fmt.Sprintf("%d spans had an invalid trace_id", res.Rejected),
		}
	}
	return resp
}
