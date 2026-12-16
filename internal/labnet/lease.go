package labnet

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
)

// Each socket is mounted for one team only. Addresses and firewall rules
// always come from the worker's configuration, never from a lease.
type Lease struct {
	Target, Owner, Server string
	Epoch                 uint64
	Open                  bool
	Sent                  int64
	Keys                  [3]string
}

type Limits struct{ KiB, Rate, Connections int }
type Drops struct{ Bandwidth, Starts, Capacity, Denied uint64 }
type Status struct {
	Limits     Limits
	Drops      Drops
	Server     string
	Handshakes [3]int64
	WebReply   bool
}

func ValidKey(s string) bool {
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || len(b) != 32 || b[31]&128 != 0 || base64.StdEncoding.EncodeToString(b) != s {
		return false
	}
	curve := ecdh.X25519()
	pub, err := curve.NewPublicKey(b)
	if err != nil {
		return false
	}
	private, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return false
	}
	_, err = private.ECDH(pub)
	return err == nil
}
