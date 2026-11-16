package policy

import (
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"testing"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
)

func mustParse(t *testing.T, doc string) *Set {
	t.Helper()
	s, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func kv(k, v string) *commonpb.KeyValue { return &commonpb.KeyValue{Key: k, Value: strVal(v)} }

func attrs(kvs []*commonpb.KeyValue) map[string]string {
	m := map[string]string{}
	for _, a := range kvs {
		m[a.Key] = a.Value.GetStringValue()
	}
	return m
}

// The committed example must load, and mean what its comments say.
func TestExampleDocument(t *testing.T) {
	s, err := Load("../contracts/policy/example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if d := s.For("someone-else"); d.HeadRate() != 1 || d.RetentionDays() != 30 || !d.Redacts() {
		t.Errorf("default: rate %v, days %d, redacts %v", d.HeadRate(), d.RetentionDays(), d.Redacts())
	}
	acme := s.For("acme")
	if acme.HeadRate() != 0.25 || acme.RetentionDays() != 7 {
		t.Errorf("acme: rate %v, days %d", acme.HeadRate(), acme.RetentionDays())
	}
	if !acme.Redacts() {
		t.Error("acme left redaction out, so it must get the default's")
	}
	// globex replaced the redaction section: its own id is hidden, and the
	// default's attribute rules no longer apply to it.
	n := Counts{}
	got := attrs(s.For("globex").RedactAttributes([]*commonpb.KeyValue{kv("note", "ask GX-123456"), kv("user.email", "a@b.io")}, n))
	if got["note"] != "ask [REDACTED:globex_employee_id]" || got["user.email"] != "[REDACTED:email]" {
		t.Errorf("globex: %v", got)
	}
}

func TestRedaction(t *testing.T) {
	s := mustParse(t, `
version: 1
default:
  redaction:
    drop_attributes: ["http.request.header.authorization", "*.password"]
    mask_attributes: [user.email]
    hash_attributes: [user.id]
    patterns: [email, credit_card, bearer_token, api_key, ssn]
`)
	c := s.For("acme")
	sp := &tracepb.Span{
		Name: "chat for jane@example.com",
		Attributes: []*commonpb.KeyValue{
			kv("http.request.header.authorization", "Bearer abcdefghijklmnopqrstuvwxyz"),
			kv("db.password", "hunter2"),
			kv("user.email", "jane@example.com"),
			kv("user.id", "u-42"),
			kv("gen_ai.prompt", "My card is 4111 1111 1111 1111, email jane.doe+x@mail.example.org, SSN 123-45-6789."),
			kv("order.id", "1234567890123456"), // 16 digits, not a card (fails the checksum)
			kv("tool.args", `curl -H "Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6" https://x`),
			kv("config", "key=sk-abcdefghijklmnopqrstuvwx region=us"),
			kv("gen_ai.agent.name", "researcher"),
			{Key: "list", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_ArrayValue{ArrayValue: &commonpb.ArrayValue{Values: []*commonpb.AnyValue{strVal("ok"), strVal("mail bob@corp.com")}}}}},
			{Key: "nested", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_KvlistValue{KvlistValue: &commonpb.KeyValueList{Values: []*commonpb.KeyValue{kv("inner.password", "x"), kv("who", "amy@corp.com")}}}}},
			{Key: "tokens", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: 512}}},
		},
		Events: []*tracepb.Span_Event{{Name: "clew.decision", Attributes: []*commonpb.KeyValue{kv("clew.decision.rationale", "user said call 123-45-6789")}}},
		Links:  []*tracepb.Span_Link{{Attributes: []*commonpb.KeyValue{kv("clew.causal.edge_type", "retry"), kv("api.password", "p")}}},
		Status: &tracepb.Status{Message: "failed for jane@example.com"},
	}
	n := Counts{}
	c.RedactSpan(sp, n)
	got := attrs(sp.Attributes)

	for _, gone := range []string{"http.request.header.authorization", "db.password"} {
		if _, ok := got[gone]; ok {
			t.Errorf("%s should have been dropped", gone)
		}
	}
	want := map[string]string{
		"user.email":        "[REDACTED]",
		"gen_ai.prompt":     "My card is [REDACTED:credit_card], email [REDACTED:email], SSN [REDACTED:ssn].",
		"order.id":          "1234567890123456",
		"tool.args":         `curl -H "Authorization: [REDACTED:bearer_token]" https://x`,
		"config":            "key=[REDACTED:api_key] region=us",
		"gen_ai.agent.name": "researcher",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if h := got["user.id"]; !strings.HasPrefix(h, "sha256:") || len(h) != 7+16 {
		t.Errorf("user.id = %q, want a short hash", h)
	}
	if sp.Name != "chat for [REDACTED:email]" || sp.Status.Message != "failed for [REDACTED:email]" {
		t.Errorf("name %q, status %q", sp.Name, sp.Status.Message)
	}
	if v := sp.Events[0].Attributes[0].Value.GetStringValue(); v != "user said call [REDACTED:ssn]" {
		t.Errorf("event attribute = %q", v)
	}
	if len(sp.Links[0].Attributes) != 1 || sp.Links[0].Attributes[0].Key != "clew.causal.edge_type" {
		t.Errorf("link attributes = %v", sp.Links[0].Attributes)
	}
	// Lists and nested maps are searched too. Numbers are left alone.
	for _, a := range sp.Attributes {
		switch a.Key {
		case "list":
			if v := a.Value.GetArrayValue().Values[1].GetStringValue(); v != "mail [REDACTED:email]" {
				t.Errorf("list item = %q", v)
			}
		case "nested":
			if in := attrs(a.Value.GetKvlistValue().Values); len(in) != 1 || in["who"] != "[REDACTED:email]" {
				t.Errorf("nested = %v", in)
			}
		case "tokens":
			if a.Value.GetIntValue() != 512 {
				t.Error("an int attribute was changed")
			}
		}
	}
	if n["drop"] != 4 || n["mask"] != 1 || n["hash"] != 1 || n["email"] != 5 || n["credit_card"] != 1 || n["ssn"] != 2 {
		t.Errorf("counts = %v", n)
	}
	// Nothing sensitive is left anywhere in the span.
	text := sp.String()
	for _, secret := range []string{"jane", "hunter2", "4111", "123-45-6789", "eyJhbGci", "sk-abcdef", "u-42", "bob@", "amy@"} {
		if strings.Contains(text, secret) {
			t.Errorf("%q is still in the span after redaction", secret)
		}
	}
}

// A hash is stable (so you can group by it) and differs between tenants (so
// one tenant's hashes say nothing about another's).
func TestHashIsStableAndPerTenant(t *testing.T) {
	s := mustParse(t, "version: 1\ndefault:\n  redaction:\n    hash_attributes: [user.id]\n")
	h := func(tenant, v string) string {
		return attrs(s.For(tenant).RedactAttributes([]*commonpb.KeyValue{kv("user.id", v)}, Counts{}))["user.id"]
	}
	first := h("acme", "u-1")
	second := h("acme", "u-1")
	if first != second {
		t.Error("same tenant, same value, different hash")
	}
	if h("acme", "u-1") == h("acme", "u-2") || h("acme", "u-1") == h("globex", "u-1") {
		t.Error("hashes collide across values or tenants")
	}
}

// Head sampling: about the asked share, whole traces, same answer every time.
func TestHeadSampling(t *testing.T) {
	s := mustParse(t, "version: 1\ndefault:\n  sampling:\n    head_rate: 0.25\ntenants:\n  full:\n    sampling: { head_rate: 1 }\n")
	c := s.For("acme")
	kept := 0
	const n = 20000
	for i := 0; i < n; i++ {
		// Ids that are NOT random: a counter in the low bytes, like some SDKs make.
		id, _ := hex.DecodeString(fmt.Sprintf("%032x", i))
		k := c.Keep(id)
		if k != c.Keep(id) {
			t.Fatal("same trace id, different decision")
		}
		if k {
			kept++
		}
		if !s.For("full").Keep(id) {
			t.Fatal("head_rate 1 dropped a trace")
		}
	}
	if share := float64(kept) / n; math.Abs(share-0.25) > 0.02 {
		t.Errorf("kept %.3f of traces, asked for 0.25", share)
	}
}

func TestNoPolicyDoesNothing(t *testing.T) {
	c := None().For("anyone")
	if c.Redacts() || c.HeadRate() != 1 || c.RetentionDays() != 30 || !c.Keep([]byte{1}) {
		t.Fatalf("None() is not a no-op: %+v", c)
	}
	if s, err := LoadOrNone(""); err != nil || s.For("x").Redacts() {
		t.Fatal("LoadOrNone(\"\") should be the no-op set")
	}
}

// A mistake in the document is an error at load time, not a silent "redact nothing".
func TestBadDocumentsAreRejected(t *testing.T) {
	for name, doc := range map[string]string{
		"typo in a key":        "version: 1\ndefault:\n  redaction:\n    drop_atributes: [x]\n",
		"wrong version":        "version: 2\n",
		"no version":           "default: {}\n",
		"unknown pattern":      "version: 1\ndefault:\n  redaction:\n    patterns: [phone]\n",
		"bad regex":            "version: 1\ndefault:\n  redaction:\n    custom_patterns: [{name: x, regex: '('}]\n",
		"regex matches empty":  "version: 1\ndefault:\n  redaction:\n    custom_patterns: [{name: x, regex: 'a*'}]\n",
		"rate zero":            "version: 1\ndefault:\n  sampling: {head_rate: 0}\n",
		"rate above one":       "version: 1\ntenants:\n  acme:\n    sampling: {head_rate: 1.5}\n",
		"unknown tier":         "version: 1\ndefault:\n  retention: {tier: forever}\n",
		"empty attribute glob": "version: 1\ndefault:\n  redaction:\n    drop_attributes: ['']\n",
	} {
		if _, err := Parse([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The patterns must not eat ordinary text.
func TestPatternsLeaveOrdinaryTextAlone(t *testing.T) {
	s := mustParse(t, "version: 1\ndefault:\n  redaction:\n    patterns: [email, credit_card, bearer_token, api_key, ssn]\n")
	c := s.For("t")
	for _, text := range []string{
		"The bearer of this note arrived at 10:45.",
		"trace 4bf92f3577b34da6a3ce929d0e0e4736 span 00f067aa0ba902b7",
		"start_time_unix_nano=1700000000000000000",
		"invoke_agent researcher",
		"price 1234-5678 units, phone 555-0100",
		"version 1.2.3-rc.4 @ main",
		"sk- is a prefix, pk-short is too short",
	} {
		n := Counts{}
		if got := c.scrub(text, n); got != text {
			t.Errorf("changed ordinary text:\n in  %q\n out %q", text, got)
		}
	}
}
