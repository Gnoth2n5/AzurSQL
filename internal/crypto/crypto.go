package crypto

// Protector encrypts and decrypts sensitive credential payloads locally.
type Protector interface {
	Encrypt(plain []byte) ([]byte, error)
	Decrypt(cipher []byte) ([]byte, error)
}
