package models

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// PlatformChain is the chain key of events that belong to no municipality.
const PlatformChain = "platform"

// ChainOf names the chain an entry of this tenant belongs to: one hash chain per municipality, so a tenant's trail can be verified on
// its own and writers of different tenants never wait for each other.
func ChainOf(tenantID bson.ObjectID) string {
	if tenantID.IsZero() {
		return PlatformChain
	}
	return tenantID.Hex()
}

// AuditHash is the hash of an entry together with the hash of the entry before it: SHA-256 over the previous hash and a fixed-order
// encoding of every field that records what happened. Change, remove or insert an entry anywhere in a chain and the hashes after it
// no longer match.
func AuditHash(e *AuditEntry) string {
	type change struct{ Field, Before, After string }
	changes := make([]change, 0, len(e.Changes))
	for f, v := range e.Changes {
		changes = append(changes, change{f, v[0], v[1]})
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Field < changes[j].Field })
	payload := struct {
		Chain, PrevHash                              string
		Seq, TS                                      int64
		ActorID, ActorName, ActorRole, ActorPosition string
		Action, TargetType, TargetID, TargetLabel    string
		TenantID, Region, Province, Municipality     string
		Changes                                      []change
		Note, Outcome, IP, UserAgent, RequestID      string
	}{
		e.Chain, e.PrevHash, e.Seq, e.Timestamp.UnixMilli(),
		e.ActorID.Hex(), e.ActorName, e.ActorRole, e.ActorPosition,
		e.Action, e.TargetType, e.TargetID, e.TargetLabel,
		e.TenantID.Hex(), e.Region, e.Province, e.Municipality,
		changes, e.Note, e.Outcome, e.IP, e.UserAgent, e.RequestID,
	}
	b, _ := json.Marshal(payload) // a struct of strings and numbers: cannot fail
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ChainReport is the result of checking one chain.
type ChainReport struct {
	Chain    string
	Checked  int
	FirstSeq int64
	LastSeq  int64
	// Problems are plain sentences, the first one being the earliest break. Empty = the chain is intact.
	Problems []string
}

// ChainVerifier checks one chain entry by entry (so a long chain is never held in memory). The first entry is accepted as the start (older
// ones may have expired under AUDIT_RETENTION_DAYS, which does not break a chain); after it every entry must follow the one before, point
// at its hash and carry the hash of its own content.
type ChainVerifier struct {
	report ChainReport
	prev   *AuditEntry
}

// NewChainVerifier starts checking the named chain.
func NewChainVerifier(chain string) *ChainVerifier {
	return &ChainVerifier{report: ChainReport{Chain: chain}}
}

// Add checks the next entry (entries must come in order of seq).
func (v *ChainVerifier) Add(e AuditEntry) {
	r := &v.report
	bad := func(format string, a ...any) { r.Problems = append(r.Problems, fmt.Sprintf(format, a...)) }
	if r.Checked == 0 {
		r.FirstSeq = e.Seq
	}
	r.Checked++
	r.LastSeq = e.Seq
	if e.Chain != r.Chain {
		bad("entry %d is in chain %q, not %q", e.Seq, e.Chain, r.Chain)
	}
	if v.prev == nil {
		if e.Seq == 1 && e.PrevHash != "" {
			bad("entry 1 should start the chain but points at an earlier hash")
		}
	} else {
		if e.Seq != v.prev.Seq+1 {
			bad("entries %d to %d are missing", v.prev.Seq+1, e.Seq-1)
		}
		if e.PrevHash != v.prev.Hash {
			bad("entry %d does not point at the hash of entry %d", e.Seq, v.prev.Seq)
		}
	}
	if want := AuditHash(&e); e.Hash != want {
		bad("entry %d was changed after it was written (its hash does not match its content)", e.Seq)
	}
	v.prev = &e
}

// Report returns the result so far.
func (v *ChainVerifier) Report() ChainReport { return v.report }
