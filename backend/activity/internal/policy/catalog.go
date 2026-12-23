// Package policy freezes approved identities and converts raw events into
// normalized observations before storage is consulted.
package policy

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ohmytai/backend/activity/internal/span"
)

type Rule struct {
	Policy   Policy
	Category span.Category
}

type Policy uint8

const (
	Inherit Policy = iota // Use the app's policy, or Standard at the app level.
	Standard
	InputOnly
	Exclude // Wins over other foreground rules. Background input is always anonymous.
)

type approvedApp struct {
	name string
	rule Rule
}

// Catalog owns its maps and does not retain any input collection.
type Catalog struct {
	apps       map[string]approvedApp
	domains    map[string]Rule
	restricted bool
}

var errRules = errors.New("invalid or duplicate rule")

func Compile(apps, domains map[string]Rule) (Catalog, error) {
	c := Catalog{apps: make(map[string]approvedApp, len(apps)), domains: make(map[string]Rule, len(domains))}
	for name, rule := range apps {
		if added, err := c.Register(name, rule); !added || err != nil {
			return Catalog{}, errRules
		}
	}
	for domain, rule := range domains {
		key, ok := span.Hostname(domain)
		_, exists := c.domains[key]
		if !ok || key == "" || !rule.valid() || exists {
			return Catalog{}, errRules
		}
		c.domains[key] = rule
		if rule.Policy == Exclude || rule.Policy == InputOnly {
			c.restricted = true
		}
	}
	return c, nil
}

// Register is called under the owning Store's catalog lock after Open.
// Only byte-identical repeats are idempotent. Nothing is overwritten.
func (c Catalog) Register(name string, rule Rule) (bool, error) {
	key := strings.ToLower(name)
	item := approvedApp{name: name, rule: rule}
	if prior, ok := c.apps[key]; ok {
		if prior != item {
			return false, errRules
		}
		return false, nil
	}
	if span.NameBytes(name) > 96 || !span.ValidName(name) || !rule.valid() {
		return false, errRules
	}
	c.apps[key] = item
	return true, nil
}

// Inspect shares foreground validation and inheritance with NormalizeBatch.
// An excluded app short-circuits even a malformed domain.
func (c Catalog) Inspect(app, domain string) (Policy, bool, error) {
	_, rule, err := c.resolve(app, domain)
	return rule.Policy, c.restricted, err
}

func (r Rule) valid() bool {
	// Empty is a rule instruction to inherit, never a normalized category.
	if r.Category != "" && !r.Category.Valid() {
		return false
	}
	switch r.Policy {
	case Inherit, Standard, InputOnly, Exclude:
		return true
	}
	return false
}

// Fingerprint binds retries to the same normalized configuration. It is
// process-local and must never be persisted or exposed in diagnostics.
func (c Catalog) Fingerprint() [32]byte {
	h := sha256.New()
	for _, k := range slices.Sorted(maps.Keys(c.apps)) {
		a := c.apps[k]
		fmt.Fprintf(h, "a%q %d %q\n", a.name, a.rule.Policy, a.rule.Category)
	}
	for _, k := range slices.Sorted(maps.Keys(c.domains)) {
		r := c.domains[k]
		fmt.Fprintf(h, "d%q %d %q\n", k, r.Policy, r.Category)
	}
	var out [32]byte
	h.Sum(out[:0])
	return out
}
