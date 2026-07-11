package repositories

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// BillAssetRepository is a content-addressed store for the heavy base64 image
// data URLs (logos) that would otherwise be duplicated into every bill's
// template snapshot. The document _id IS the SHA-256 of the data URL, so two
// identical logos collapse to a single row.
//
// Rows are immutable: a given hash always maps to the same bytes. That is what
// preserves reprint immutability — an old bill that references a hash always
// resolves its original logo, and when an owner changes the template logo the
// new bytes simply hash to a NEW id while old bills keep theirs. The store is
// therefore append-only and never garbage-collected (it holds ~one row per
// distinct logo ever used — a handful per apartment).
type BillAssetRepository struct {
	coll *mongo.Collection

	mu    sync.RWMutex
	cache map[string]string // hash -> data URL; process-local (logos are few)
}

// maxCachedAssetBytes bounds what the in-process cache holds. Logos/signatures
// are small, but lease contracts now store whole PDFs here (up to a few MB) —
// caching those would let memory grow with distinct uploaded contracts. Larger
// blobs still persist to Mongo; they just re-fetch on read instead of pinning
// megabytes in the map.
const maxCachedAssetBytes = 256 * 1024

func NewBillAssetRepository(db *mongo.Database) *BillAssetRepository {
	return &BillAssetRepository{
		coll:  db.Collection("bill_assets"),
		cache: make(map[string]string),
	}
}

// Put stores a data URL (deduped by content hash) and returns its hash. An
// empty input returns ("", nil) — nothing to store. Idempotent and cheap to
// re-call: a hash already seen this process skips the DB round-trip entirely.
func (r *BillAssetRepository) Put(ctx context.Context, dataURL string) (string, error) {
	if dataURL == "" {
		return "", nil
	}
	sum := sha256.Sum256([]byte(dataURL))
	hash := hex.EncodeToString(sum[:])

	r.mu.RLock()
	_, seen := r.cache[hash]
	r.mu.RUnlock()
	if seen {
		return hash, nil
	}

	_, err := r.coll.UpdateByID(ctx, hash,
		bson.M{"$setOnInsert": bson.M{
			"data_url":   dataURL,
			"byte_len":   len(dataURL),
			"created_at": time.Now().UTC(),
		}},
		options.UpdateOne().SetUpsert(true),
	)
	if err != nil {
		return "", err
	}
	if len(dataURL) <= maxCachedAssetBytes {
		r.mu.Lock()
		r.cache[hash] = dataURL
		r.mu.Unlock()
	}
	return hash, nil
}

// Get resolves a hash back to its data URL, cached in-process (the working set
// is ~one logo per apartment). Returns ("", nil) when the hash is unknown —
// callers treat that as "no logo", the same as a template without one.
func (r *BillAssetRepository) Get(ctx context.Context, hash string) (string, error) {
	if hash == "" {
		return "", nil
	}
	r.mu.RLock()
	v, ok := r.cache[hash]
	r.mu.RUnlock()
	if ok {
		return v, nil
	}

	var doc struct {
		DataURL string `bson:"data_url"`
	}
	err := r.coll.FindOne(ctx, bson.M{"_id": hash}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if len(doc.DataURL) <= maxCachedAssetBytes {
		r.mu.Lock()
		r.cache[hash] = doc.DataURL
		r.mu.Unlock()
	}
	return doc.DataURL, nil
}

// hydrateLogo fills *logo from the asset store when the snapshot carries a
// LogoAssetID but no inline logo (i.e. a deduped, post-change bill). Old bills
// with an inline LogoDataURL, or a nil asset store, are left untouched — so
// this is safe to call from every read path unconditionally.
func hydrateLogo(ctx context.Context, assets *BillAssetRepository, assetID string, logo *string) {
	if assets == nil || assetID == "" || *logo != "" {
		return
	}
	if url, err := assets.Get(ctx, assetID); err == nil {
		*logo = url
	}
}
