package crypto

import (
	"bytes"
	"testing"
)

func TestProtectorRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p, err := NewProtector(dir)
	if err != nil {
		t.Fatalf("NewProtector failed: %v", err)
	}

	plain := []byte("s3cr3t!P@ss#123")
	enc, err := p.Encrypt(plain)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if bytes.Equal(enc, plain) {
		t.Fatalf("ciphertext must not equal plaintext")
	}

	dec, err := p.Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if !bytes.Equal(dec, plain) {
		t.Fatalf("got %q want %q", dec, plain)
	}

	// Reloading protector from same dir must still decrypt.
	p2, err := NewProtector(dir)
	if err != nil {
		t.Fatalf("NewProtector reload failed: %v", err)
	}
	dec2, err := p2.Decrypt(enc)
	if err != nil || !bytes.Equal(dec2, plain) {
		t.Fatalf("reload decrypt failed: %v", err)
	}
}

func TestProtectorEmptyAndTamper(t *testing.T) {
	p, err := NewProtector(t.TempDir())
	if err != nil {
		t.Fatalf("NewProtector failed: %v", err)
	}

	enc, err := p.Encrypt(nil)
	if err != nil || len(enc) != 0 {
		t.Fatalf("expected empty encrypt result, got len=%d err=%v", len(enc), err)
	}
	dec, err := p.Decrypt(nil)
	if err != nil || len(dec) != 0 {
		t.Fatalf("expected empty decrypt result, got len=%d err=%v", len(dec), err)
	}

	cipher, err := p.Encrypt([]byte("abc"))
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	cipher[len(cipher)-1] ^= 0xFF
	if _, err := p.Decrypt(cipher); err == nil {
		t.Fatalf("expected error on tampered ciphertext")
	}
}
