// Package policy is the policy engine, v1 (contract 8).
//
// A policy document says, per tenant, three things:
//
//	redaction  what to remove from spans before they are stored
//	sampling   what share of traces to keep (head sampling, by trace id)
//	retention  how long the tenant's spans live
//
// All three are enforced at ingest: redaction and sampling in the receiver,
// before a span reaches the log; retention by the processor, which stamps
// each row with its lifetime. Nothing downstream has to remember to do it,
// and what was redacted never exists on our disks.
//
// The document format is contracts/policy/ (JSON Schema + example).
package policy

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
	"gopkg.in/yaml.v3"
)

// Document is the YAML file.
type Document struct {
	Version int               `yaml:"version"`
	Default Policy            `yaml:"default"`
	Tenants map[string]Policy `yaml:"tenants"`
}

// Policy is one tenant's rules. A section a tenant leaves out comes from
// the default. A section it sets replaces the default's section whole;
// sections are not merged field by field, so reading one tenant's block
// tells you everything about that section.
type Policy struct {
	Redaction *Redaction `yaml:"redaction"`
	Sampling  *Sampling  `yaml:"sampling"`
	Retention *Retention `yaml:"retention"`
}

type Redaction struct {
	// Attribute keys. "*" matches any run of characters.
	DropAttributes []string `yaml:"drop_attributes"` // remove the attribute
	MaskAttributes []string `yaml:"mask_attributes"` // keep the key, value becomes [REDACTED]
	HashAttributes []string `yaml:"hash_attributes"` // value becomes a stable hash: still joinable, not readable
	// Built-in value patterns, looked for inside every remaining string
	// value, span name, status message and event: email, credit_card,
	// bearer_token, api_key, ssn.
	Patterns []string `yaml:"patterns"`
	// Your own patterns. RE2 syntax, so a pattern cannot be made to run
	// forever on hostile input.
	CustomPatterns []CustomPattern `yaml:"custom_patterns"`
}

type CustomPattern struct {
	Name  string `yaml:"name"`
	Regex string `yaml:"regex"`
}

type Sampling struct {
	// HeadRate is the share of traces kept, 0 < rate <= 1. The decision is
	// a function of the trace id, so every receiver agrees and a trace is
	// kept or dropped whole.
	HeadRate float64 `yaml:"head_rate"`
}

type Retention struct {
	Tier string `yaml:"tier"` // short | standard | long
}

// TierDays is how long each retention tier keeps spans.
var TierDays = map[string]int{"short": 7, "standard": 30, "long": 90}

var builtin = map[string]*regexp.Regexp{
	"email":        regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`),
	"credit_card":  regexp.MustCompile(`\b\d(?:[ \-]?\d){12,18}\b`), // plus a Luhn check, below
	"bearer_token": regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/\-]{16,}=*`),
	"api_key":      regexp.MustCompile(`\b(?:sk|pk|rk)-[A-Za-z0-9_\-]{16,}\b|\bclew_[0-9a-f]{32,}\b|\bAKIA[0-9A-Z]{16}\b|\bgh[pousr]_[A-Za-z0-9]{30,}\b`),
	"ssn":          regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`),
}

// Set is a loaded document with every tenant's policy compiled.
type Set struct {
	def     *Compiled
	tenants map[string]*Compiled
}

// Load reads and checks a policy file.
func Load(path string) (*Set, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s, err := Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// Parse checks a document and compiles it. Unknown keys are errors: a typo
// in "drop_atributes" must not silently mean "redact nothing".
func Parse(raw []byte) (*Set, error) {
	var doc Document
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("policy document: %w", err)
	}
	if doc.Version != 1 {
		return nil, fmt.Errorf("policy document: version is %d, this build reads version 1", doc.Version)
	}
	def, err := compile("default", doc.Default)
	if err != nil {
		return nil, err
	}
	set := &Set{def: def, tenants: map[string]*Compiled{}}
	for name, p := range doc.Tenants {
		if p.Redaction == nil {
			p.Redaction = doc.Default.Redaction
		}
		if p.Sampling == nil {
			p.Sampling = doc.Default.Sampling
		}
		if p.Retention == nil {
			p.Retention = doc.Default.Retention
		}
		c, err := compile(name, p)
		if err != nil {
			return nil, err
		}
		set.tenants[name] = c
	}
	return set, nil
}

// None is the policy set that does nothing: keep everything, redact
// nothing, standard retention. Used when no policy file is configured.
func None() *Set {
	c, _ := compile("default", Policy{})
	return &Set{def: c, tenants: map[string]*Compiled{}}
}

// For returns a tenant's policy. Tenants not named in the document get the default.
func (s *Set) For(tenant string) *Compiled {
	if c, ok := s.tenants[tenant]; ok {
		return c
	}
	// The default's hashes are salted per tenant, so it cannot be shared as is.
	return s.def.forTenant(tenant)
}

// Compiled is one tenant's policy, ready to apply.
type Compiled struct {
	tenant   string
	drop     []*regexp.Regexp
	mask     []*regexp.Regexp
	hash     []*regexp.Regexp
	patterns []namedPattern
	headRate float64
	keepBelo uint64 // keep a trace when hash(trace id) < keepBelo
	days     int
}

type namedPattern struct {
	name string
	re   *regexp.Regexp
	luhn bool
}

func (c *Compiled) forTenant(tenant string) *Compiled {
	cp := *c
	cp.tenant = tenant
	return &cp
}

func compile(tenant string, p Policy) (*Compiled, error) {
	c := &Compiled{tenant: tenant, headRate: 1, keepBelo: ^uint64(0), days: TierDays["standard"]}
	where := "policy for " + tenant

	if r := p.Redaction; r != nil {
		for _, list := range []struct {
			name string
			in   []string
			out  *[]*regexp.Regexp
		}{{"drop_attributes", r.DropAttributes, &c.drop}, {"mask_attributes", r.MaskAttributes, &c.mask}, {"hash_attributes", r.HashAttributes, &c.hash}} {
			for _, g := range list.in {
				if strings.TrimSpace(g) == "" {
					return nil, fmt.Errorf("%s: redaction.%s has an empty entry", where, list.name)
				}
				*list.out = append(*list.out, globToRegexp(g))
			}
		}
		for _, name := range r.Patterns {
			re, ok := builtin[name]
			if !ok {
				return nil, fmt.Errorf("%s: unknown pattern %q; built-ins are %s", where, name, strings.Join(builtinNames(), ", "))
			}
			c.patterns = append(c.patterns, namedPattern{name: name, re: re, luhn: name == "credit_card"})
		}
		for _, cp := range r.CustomPatterns {
			if cp.Name == "" || cp.Regex == "" {
				return nil, fmt.Errorf("%s: a custom pattern needs both name and regex", where)
			}
			re, err := regexp.Compile(cp.Regex)
			if err != nil {
				return nil, fmt.Errorf("%s: custom pattern %q: %w", where, cp.Name, err)
			}
			if re.MatchString("") {
				return nil, fmt.Errorf("%s: custom pattern %q matches the empty string; it would redact everything", where, cp.Name)
			}
			c.patterns = append(c.patterns, namedPattern{name: cp.Name, re: re})
		}
	}
	if s := p.Sampling; s != nil {
		if s.HeadRate <= 0 || s.HeadRate > 1 {
			return nil, fmt.Errorf("%s: sampling.head_rate must be more than 0 and at most 1, got %v", where, s.HeadRate)
		}
		c.headRate = s.HeadRate
		if s.HeadRate < 1 {
			c.keepBelo = uint64(s.HeadRate * float64(1<<63) * 2)
		}
	}
	if r := p.Retention; r != nil {
		d, ok := TierDays[r.Tier]
		if !ok {
			return nil, fmt.Errorf("%s: retention.tier must be short, standard or long, got %q", where, r.Tier)
		}
		c.days = d
	}
	return c, nil
}

func builtinNames() []string {
	out := make([]string, 0, len(builtin))
	for n := range builtin {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func globToRegexp(g string) *regexp.Regexp {
	parts := strings.Split(g, "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	return regexp.MustCompile("^" + strings.Join(parts, ".*") + "$")
}

// ---- sampling ----

// HeadRate is the share of traces this tenant keeps.
func (c *Compiled) HeadRate() float64 { return c.headRate }

// Keep says whether a trace is kept. Same trace id, same answer, on every
// receiver. The id is hashed first: ids from some SDKs are not uniformly
// random (timestamps in the high bytes), and sampling on raw bytes would be
// biased.
func (c *Compiled) Keep(traceID []byte) bool {
	if c.headRate >= 1 {
		return true
	}
	h := sha256.Sum256(traceID)
	return binary.BigEndian.Uint64(h[:8]) < c.keepBelo
}

// ---- retention ----

// RetentionDays is how long this tenant's spans are kept.
func (c *Compiled) RetentionDays() int { return c.days }

// ---- redaction ----

// Redacts is false when the policy has no redaction rules at all, so the
// caller can skip the walk over every attribute.
func (c *Compiled) Redacts() bool {
	return len(c.drop)+len(c.mask)+len(c.hash)+len(c.patterns) > 0
}

const masked = "[REDACTED]"

// Counts says how many values each rule changed. Keys are "drop", "mask",
// "hash" and pattern names. For metrics; never contains the values.
type Counts map[string]int

// RedactSpan applies the policy to one span, in place: its attributes,
// its events' and links' attributes, its name and status message.
func (c *Compiled) RedactSpan(sp *tracepb.Span, n Counts) {
	sp.Attributes = c.RedactAttributes(sp.Attributes, n)
	for _, ev := range sp.Events {
		ev.Attributes = c.RedactAttributes(ev.Attributes, n)
		ev.Name = c.scrub(ev.Name, n)
	}
	for _, l := range sp.Links {
		l.Attributes = c.RedactAttributes(l.Attributes, n)
	}
	sp.Name = c.scrub(sp.Name, n)
	if sp.Status != nil {
		sp.Status.Message = c.scrub(sp.Status.Message, n)
	}
}

// RedactAttributes applies the policy to a list of attributes and returns
// the list to keep. Key rules go first (drop, then hash, then mask); value
// patterns run on whatever strings are left.
func (c *Compiled) RedactAttributes(kvs []*commonpb.KeyValue, n Counts) []*commonpb.KeyValue {
	out := kvs[:0]
	for _, kv := range kvs {
		switch {
		case matchAny(c.drop, kv.Key):
			n["drop"]++
			continue
		case matchAny(c.hash, kv.Key):
			kv.Value = strVal(c.hashValue(kv.Value))
			n["hash"]++
		case matchAny(c.mask, kv.Key):
			kv.Value = strVal(masked)
			n["mask"]++
		default:
			c.scrubValue(kv.Value, n)
		}
		out = append(out, kv)
	}
	// Do not leave dropped attributes reachable through the old backing array.
	for i := len(out); i < len(kvs); i++ {
		kvs[i] = nil
	}
	return out
}

func matchAny(res []*regexp.Regexp, key string) bool {
	for _, re := range res {
		if re.MatchString(key) {
			return true
		}
	}
	return false
}

func strVal(s string) *commonpb.AnyValue {
	return &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: s}}
}

// hashValue gives a short stable stand-in for a value. The tenant id is
// mixed in, so the same user id in two tenants does not hash the same.
// This is pseudonymisation: a small set of values (say, a list of known
// emails) can still be matched by hashing each guess.
func (c *Compiled) hashValue(v *commonpb.AnyValue) string {
	h := sha256.New()
	h.Write([]byte(c.tenant))
	h.Write([]byte{0})
	h.Write(stableBytes(v))
	return "sha256:" + hex.EncodeToString(h.Sum(nil)[:8])
}

// stableBytes turns a value into bytes that are the same on every run and
// every build. (protobuf's own String() is unstable on purpose.)
func stableBytes(v *commonpb.AnyValue) []byte {
	switch x := v.GetValue().(type) {
	case *commonpb.AnyValue_StringValue:
		return []byte(x.StringValue)
	case *commonpb.AnyValue_IntValue:
		return strconv.AppendInt(nil, x.IntValue, 10)
	case *commonpb.AnyValue_BoolValue:
		return strconv.AppendBool(nil, x.BoolValue)
	case *commonpb.AnyValue_DoubleValue:
		return strconv.AppendFloat(nil, x.DoubleValue, 'g', -1, 64)
	case *commonpb.AnyValue_BytesValue:
		return x.BytesValue
	}
	raw, _ := proto.MarshalOptions{Deterministic: true}.Marshal(v)
	return raw
}

// scrubValue runs the value patterns over a value, going into lists and maps.
func (c *Compiled) scrubValue(v *commonpb.AnyValue, n Counts) {
	if len(c.patterns) == 0 || v == nil {
		return
	}
	switch x := v.Value.(type) {
	case *commonpb.AnyValue_StringValue:
		x.StringValue = c.scrub(x.StringValue, n)
	case *commonpb.AnyValue_ArrayValue:
		for _, e := range x.ArrayValue.GetValues() {
			c.scrubValue(e, n)
		}
	case *commonpb.AnyValue_KvlistValue:
		x.KvlistValue.Values = c.RedactAttributes(x.KvlistValue.Values, n)
	}
}

func (c *Compiled) scrub(s string, n Counts) string {
	if s == "" {
		return s
	}
	for _, p := range c.patterns {
		if !p.re.MatchString(s) {
			continue
		}
		s = p.re.ReplaceAllStringFunc(s, func(m string) string {
			if p.luhn && !luhnOK(m) {
				return m // 16 digits that are not a card number: an order id, a timestamp
			}
			n[p.name]++
			return "[REDACTED:" + p.name + "]"
		})
	}
	return s
}

// luhnOK is the checksum every real card number passes.
func luhnOK(s string) bool {
	sum, digits, double := 0, 0, false
	for i := len(s) - 1; i >= 0; i-- {
		ch := s[i]
		if ch == ' ' || ch == '-' {
			continue
		}
		d := int(ch - '0')
		if double {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
		digits++
	}
	return digits >= 13 && sum%10 == 0
}

// LoadOrNone loads the file, or returns the do-nothing set when path is empty.
func LoadOrNone(path string) (*Set, error) {
	if path == "" {
		return None(), nil
	}
	return Load(path)
}
