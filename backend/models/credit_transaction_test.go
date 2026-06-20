package models

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// The whole point of keying the bill-creation charge on (apartment, room number,
// year, month) instead of the room's ObjectID is that deleting a room and
// re-creating it (which mints a NEW ObjectID but keeps the same number) must not
// incur a second charge for a month already paid. These tests pin that contract.
func TestBillChargeRef(t *testing.T) {
	apt := bson.NewObjectID()
	otherApt := bson.NewObjectID()

	// Delete + recreate room "101": same apartment, same number, same period —
	// the room ObjectID is gone/new but the ref must be byte-identical so
	// HasCharge short-circuits the second create.
	before := BillChargeRef(apt, "101", 2026, 6)
	afterRecreate := BillChargeRef(apt, "101", 2026, 6)
	if before != afterRecreate {
		t.Fatalf("ref must be stable across room delete/recreate: %q != %q", before, afterRecreate)
	}

	// Whitespace differences in the stored room number shouldn't split the key.
	if BillChargeRef(apt, " 101 ", 2026, 6) != before {
		t.Errorf("ref must normalize surrounding whitespace in room number")
	}

	// Distinctness: a different room number, period, or apartment is a
	// different billable slot and must produce a different ref.
	cases := map[string]string{
		"other room":      BillChargeRef(apt, "102", 2026, 6),
		"other month":     BillChargeRef(apt, "101", 2026, 7),
		"other year":      BillChargeRef(apt, "101", 2027, 6),
		"other apartment": BillChargeRef(otherApt, "101", 2026, 6),
	}
	for name, ref := range cases {
		if ref == before {
			t.Errorf("%s should produce a distinct ref, got same as base %q", name, before)
		}
	}
}
