package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
)

var envelopeMagic = []byte("SRTCENC1")
var envelopeAAD = []byte("SENTINELLA RTC Linux vault/TLS envelope v1")

func sealEnvelope(clear, key []byte) ([]byte, error) {
	if len(key) != 32 || len(clear) > maxVaultBytes {
		return nil, errors.New("chave ou tamanho de cofre invalido")
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, errVault
	}
	g, e := cipher.NewGCM(block)
	if e != nil {
		return nil, errVault
	}
	nonce := make([]byte, g.NonceSize())
	if _, e = rand.Read(nonce); e != nil {
		return nil, errVault
	}
	prefix := append(append([]byte{}, envelopeMagic...), nonce...)
	return g.Seal(prefix, nonce, clear, envelopeAAD), nil
}
func openEnvelope(data, key []byte) ([]byte, error) {
	if len(key) != 32 || len(data) > maxVaultBytes+64 || len(data) < 8+12+16 || !bytes.Equal(data[:8], envelopeMagic) {
		return nil, errVault
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, errVault
	}
	g, e := cipher.NewGCM(block)
	if e != nil {
		return nil, errVault
	}
	return g.Open(nil, data[8:20], data[20:], envelopeAAD)
}
