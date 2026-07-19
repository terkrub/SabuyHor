package main

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// templateOrder is the priority used when backfilling the shared profile: the
// first non-empty value across these template collections wins.
var templateOrder = []string{
	"bill_templates",
	"move_in_templates",
	"reservation_templates",
	"lease_templates",
}

// sharedStringKeysByColl lists the shared identity+payment string fields each
// template collection holds (so migration knows which to clear so they inherit).
var sharedStringKeysByColl = map[string][]string{
	"bill_templates": {
		"business_name", "address", "contact_line", "logo_data_url",
		"bank_account_name", "bank_account_name_en", "bank_account_number", "bank_name", "bank_id",
		"qr_data_url", "qr_caption", "prompt_pay_id", "prompt_pay_id_kind",
	},
	"move_in_templates": {
		"business_name", "address", "contact_line", "logo_data_url",
		"bank_account_name", "bank_account_number", "bank_name", "qr_data_url", "qr_caption",
	},
	"reservation_templates": {
		"business_name", "address", "contact_line", "logo_data_url",
		"bank_account_name", "bank_account_number", "bank_name", "qr_data_url", "qr_caption",
	},
	"lease_templates": {"business_name", "address", "logo_data_url"},
}

// migrateApartmentProfiles is a one-time, idempotent backfill: for every
// apartment that has a template but no shared profile yet, it builds the profile
// from the first non-empty value across its templates (bill wins), inserts it,
// and then clears those shared fields on every template so they INHERIT the
// profile going forward (unifying them — the whole point of the change). Runs on
// every startup but skips apartments that already have a profile, so it's safe.
func migrateApartmentProfiles(ctx context.Context, db *mongo.Database) (int, error) {
	profiles := db.Collection("apartment_profiles")

	// Collect every (owner_id, apartment_id) that owns any template.
	type pair struct{ owner, apt bson.ObjectID }
	pairs := map[string]pair{}
	for _, coll := range templateOrder {
		cur, err := db.Collection(coll).Find(ctx, bson.M{})
		if err != nil {
			return 0, err
		}
		for cur.Next(ctx) {
			var d bson.M
			if cur.Decode(&d) != nil {
				continue
			}
			o, ok1 := d["owner_id"].(bson.ObjectID)
			a, ok2 := d["apartment_id"].(bson.ObjectID)
			if ok1 && ok2 {
				pairs[o.Hex()+":"+a.Hex()] = pair{o, a}
			}
		}
		_ = cur.Close(ctx)
	}

	migrated := 0
	for _, p := range pairs {
		if n, _ := profiles.CountDocuments(ctx, bson.M{"owner_id": p.owner, "apartment_id": p.apt}); n > 0 {
			continue // already migrated
		}
		// Read each template doc (may be absent).
		docs := map[string]bson.M{}
		for _, coll := range templateOrder {
			var d bson.M
			if err := db.Collection(coll).FindOne(ctx, bson.M{"owner_id": p.owner, "apartment_id": p.apt}).Decode(&d); err == nil {
				docs[coll] = d
			}
		}
		pick := func(key string) string {
			for _, coll := range templateOrder {
				if d, ok := docs[coll]; ok {
					if s, ok := d[key].(string); ok && s != "" {
						return s
					}
				}
			}
			return ""
		}
		// Logo image + size must come from the SAME template (a size from one and
		// an image from another would mis-scale the logo).
		logoURL, logoSize := "", int32(0)
		for _, coll := range templateOrder {
			if d, ok := docs[coll]; ok {
				if s, ok := d["logo_data_url"].(string); ok && s != "" {
					logoURL = s
					switch v := d["logo_size"].(type) {
					case int32:
						logoSize = v
					case int64:
						logoSize = int32(v)
					case int:
						logoSize = int32(v)
					}
					break
				}
			}
		}
		now := time.Now().UTC()
		prof := bson.M{
			"owner_id":             p.owner,
			"apartment_id":         p.apt,
			"business_name":        pick("business_name"),
			"address":              pick("address"),
			"contact_line":         pick("contact_line"),
			"logo_data_url":        logoURL,
			"logo_size":            logoSize,
			"bank_account_name":    pick("bank_account_name"),
			"bank_account_name_en": pick("bank_account_name_en"),
			"bank_account_number":  pick("bank_account_number"),
			"bank_name":            pick("bank_name"),
			"bank_id":              pick("bank_id"),
			"qr_data_url":          pick("qr_data_url"),
			"qr_caption":           pick("qr_caption"),
			"prompt_pay_id":        pick("prompt_pay_id"),
			"prompt_pay_id_kind":   pick("prompt_pay_id_kind"),
			"created_at":           now,
			"updated_at":           now,
		}
		if _, err := profiles.InsertOne(ctx, prof); err != nil {
			continue // unique-index race or transient error — leave for next run
		}
		// Clear the shared fields on every template so they inherit the profile.
		for coll, keys := range sharedStringKeysByColl {
			if _, ok := docs[coll]; !ok {
				continue
			}
			set := bson.M{"logo_size": 0}
			for _, k := range keys {
				set[k] = ""
			}
			_, _ = db.Collection(coll).UpdateOne(ctx,
				bson.M{"owner_id": p.owner, "apartment_id": p.apt}, bson.M{"$set": set})
		}
		migrated++
	}
	return migrated, nil
}
