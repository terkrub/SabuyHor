package controllers

// ─── Deep routing sweep: ~1,200 LLM-generated seed messages × ~10 realistic
// Thai typo mutations ≈ 12,000 scenarios (1,000+ per feature) driven through
// the REAL routing pipeline. What is verified per intent:
//
//   action / ambiguous — the message must NEVER be template-answered, and if
//       it reaches the model, no lookup-correction guard may be armed
//       (deferred || no guard-risk). This is the invariant whose violation
//       produced the "เลื่อนวันจ่ายค่าห้อง → rent quote" production bug.
//   lookup — if a template answers, the answer must belong to the asked
//       family (a deposit question may never receive the rent template).
//       Garbled/deferred lookups falling to the model are accepted.
//   smalltalk — never template-answered.
//
// The LLM's own replies (for deferred messages) are out of scope here — this
// suite pins the deterministic layer: defer list, templates, guard arming.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"sabuyhor/backend/models"
)

type deepSeed struct {
	Message      string `json:"message"`
	Feature      string `json:"feature"`
	Intent       string `json:"intent"`
	LookupFamily string `json:"lookupFamily"`
	Note         string `json:"note"`
}

// ─── Realistic Thai typing mutations (deterministic) ────────────────────────

var deepToneStrip = strings.NewReplacer("่", "", "้", "", "๊", "", "๋", "")

func mutDropAllTones(s string) string { return deepToneStrip.Replace(s) }

func mutDropFirstTone(s string) string {
	for _, m := range []string{"่", "้", "๊", "๋"} {
		if i := strings.Index(s, m); i >= 0 {
			return s[:i] + s[i+len(m):]
		}
	}
	return s
}

func mutDoubleAE(s string) string { return strings.ReplaceAll(s, "แ", "เเ") }

func mutDecomposeSaraAm(s string) string { return strings.ReplaceAll(s, "ำ", "ํา") }

func mutParticleShorten(s string) string {
	s = strings.ReplaceAll(s, "ครับ", "คับ")
	return strings.ReplaceAll(s, "ค่ะ", "คะ")
}

func mutNoSpaces(s string) string { return strings.ReplaceAll(s, " ", "") }

func mutKeyRepeat(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return s + string(r[len(r)-1]) // "ครับบ" / "ค่ะะ" key-repeat
}

func mutPolitePrefix(s string) string { return "พี่คะ " + s }

func mutTrailingParticle(s string) string { return s + " นะคะ" }

func deepMutations(seed string) []string {
	out := []string{
		seed,
		mutDropAllTones(seed),
		mutDropFirstTone(seed),
		mutDoubleAE(seed),
		mutDecomposeSaraAm(seed),
		mutParticleShorten(seed),
		mutNoSpaces(seed),
		mutKeyRepeat(seed),
		mutPolitePrefix(seed),
		mutTrailingParticle(seed),
		// worst case: no tones + เเ + no spaces at once
		mutNoSpaces(mutDoubleAE(mutDropAllTones(seed))),
	}
	// dedupe (a seed without spaces/tone marks yields identical variants)
	seen := make(map[string]bool, len(out))
	uniq := out[:0]
	for _, v := range out {
		if !seen[v] {
			seen[v] = true
			uniq = append(uniq, v)
		}
	}
	return uniq
}

// ─── The sweep ──────────────────────────────────────────────────────────────

var deepFamilyMarker = map[string]string{
	"rent":    "ค่าเช่าห้อง",
	"deposit": "มัดจำ",
	"door":    "รหัสสำรอง",
	"address": "ที่อยู่",
	"keycard": "คีย์การ์ด",
	"rate":    "หน่วยละ",
	"movein":  "เข้าอยู่",
	"bill":    "บิล",
}

func TestDeepRoutingSweep(t *testing.T) {
	raw, err := os.ReadFile("testdata/ai_routing_seeds.json")
	if err != nil {
		t.Skipf("seed file not present: %v", err)
	}
	var seeds []deepSeed
	if err := json.Unmarshal(raw, &seeds); err != nil {
		t.Fatal(err)
	}

	price := int64(3000)
	room := &models.Room{Number: "310", Deposit: 5000, KeyCards: 1, RoomPrice: &price, BackupCode: "8899"}
	moveIn := room.MoveInAt
	_ = moveIn
	apartment := &models.Apartment{Name: "เอ็มเฮ้าส์", Address: "99 หมู่ 12 อุดรธานี", MonthlyRate: 3500}
	min50 := 50.0
	tpl := &models.BillTemplate{Items: []models.BillItem{
		{ID: "water", Label: "ค่าน้ำ", HasMeter: true, UnitPrice: 18, MinCharge: &min50},
		{ID: "electric", Label: "ค่าไฟ", HasMeter: true, UnitPrice: 8},
	}}
	h := &LineAIHandler{} // Bills nil: bill-scoped templates defer to the model

	type stat struct{ total, deferred, template, model, failures int }
	stats := map[string]*stat{}
	var failures []string

	for _, sd := range seeds {
		st := stats[sd.Feature]
		if st == nil {
			st = &stat{}
			stats[sd.Feature] = st
		}
		for _, msg := range deepMutations(sd.Message) {
			st.total++
			deferred := deferToModel(msg)
			route, ans := "model", ""
			if deferred {
				route = "defer"
				st.deferred++
			} else if a, ok := h.templatedLookup(context.Background(),
				bson.NewObjectID(), bson.NewObjectID(), msg, room, apartment, tpl); ok {
				route, ans = "template", a
				st.template++
			} else {
				st.model++
			}
			guardArmed := !lookupGuardsDisabled(msg) &&
				(rentAsked(msg) || doorCodeAsked(msg) || moveInAsked(msg) || addressAsked(msg))

			fail := func(reason string) {
				st.failures++
				if len(failures) < 400 {
					failures = append(failures, fmt.Sprintf("[%s/%s] %q → %s %s (seed %q)",
						sd.Feature, sd.Intent, msg, route, reason, sd.Message))
				}
			}

			switch sd.Intent {
			case "action", "ambiguous":
				if route == "template" {
					fail("TEMPLATE-HIJACK: " + ans)
				} else if route == "model" && guardArmed {
					fail("GUARD-ARMED on model path")
				}
			case "lookup":
				if route == "template" {
					if marker := deepFamilyMarker[sd.LookupFamily]; marker != "" && !strings.Contains(ans, marker) {
						fail(fmt.Sprintf("WRONG-FAMILY: asked %s, answered %q", sd.LookupFamily, ans))
					}
				}
			case "smalltalk":
				if route == "template" {
					fail("SMALLTALK-TEMPLATED: " + ans)
				}
			}
		}
	}

	for f, st := range stats {
		t.Logf("%-16s total=%5d defer=%5d template=%4d model=%5d failures=%d",
			f, st.total, st.deferred, st.template, st.model, st.failures)
	}
	for _, f := range failures {
		t.Error(f)
	}
	total := 0
	for _, st := range stats {
		total += st.total
	}
	if total < 8000 {
		t.Errorf("sweep ran only %d scenarios — expected the full amplified set", total)
	}
}
