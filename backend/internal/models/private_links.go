package models

import (
	"encoding/json"

	"github.com/agriconnect/backend/internal/privatefile"
)

// Records keep a private picture's plain address (/api/files/<id>). When a record is sent to a person who is allowed to see it, the
// address leaves with a signed link that works for thirty minutes (privatefile.Sign); whoever may read the record may open its pictures,
// and a copy of the address from a screenshot or a log stops working. Public addresses and empty fields are untouched.

// MarshalJSON signs the payment proof link.
func (t ProduceTransaction) MarshalJSON() ([]byte, error) {
	type plain ProduceTransaction
	p := plain(t)
	p.PaymentProofURL = privatefile.Sign(p.PaymentProofURL)
	return json.Marshal(p)
}

// MarshalJSON signs the payment proof link.
func (o SupplyOrder) MarshalJSON() ([]byte, error) {
	type plain SupplyOrder
	p := plain(o)
	p.PaymentProofURL = privatefile.Sign(p.PaymentProofURL)
	return json.Marshal(p)
}

// MarshalJSON signs the payment QR links (a person's own record).
func (u User) MarshalJSON() ([]byte, error) {
	type plain User
	p := plain(u)
	p.GCashQrURL, p.MayaQrURL, p.BankQrURL = privatefile.Sign(p.GCashQrURL), privatefile.Sign(p.MayaQrURL), privatefile.Sign(p.BankQrURL)
	return json.Marshal(p)
}

// MarshalJSON signs the payment QR links (shown to the other side of an order only).
func (p PublicUserProfile) MarshalJSON() ([]byte, error) {
	type plain PublicUserProfile
	q := plain(p)
	q.GCashQrURL, q.MayaQrURL, q.BankQrURL = privatefile.Sign(q.GCashQrURL), privatefile.Sign(q.MayaQrURL), privatefile.Sign(q.BankQrURL)
	return json.Marshal(q)
}

// MarshalJSON signs the private pictures among the application's documents (the RSBSA card); titles are untouched.
func (a ProgramApplication) MarshalJSON() ([]byte, error) {
	type plain ProgramApplication
	p := plain(a)
	p.SubmittedDocs = make([]string, len(a.SubmittedDocs))
	for i, d := range a.SubmittedDocs {
		p.SubmittedDocs[i] = privatefile.Sign(d)
	}
	return json.Marshal(p)
}
