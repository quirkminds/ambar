# 0007. Cryptography without elliptic curves in Ambar's code

- Status: accepted
- Date: 2026-12-15

## Context

In December 2026 the NSA asked operators to move to post-quantum cryptography immediately, citing new discoveries that affect cryptography in use. Its advisory flags every elliptic curve other than P-384 and P-521, and EdDSA. A break of P-256 has been reported but not confirmed. RSA, SHA-2 and AES are not flagged. A large quantum computer would break every elliptic curve and RSA, while SHA-2 and AES with 256-bit keys keep a margin of about 2^128.

The API's own code uses only `crypto/rand`, SHA-256, HMAC-SHA256 and constant-time comparison. It has no elliptic curves, signatures, JWTs or encryption of its own. Curves appear only in TLS (key exchange and certificates), which the Go runtime and Cloudflare handle: the VPS opens no port, and visitors reach it through a Cloudflare Tunnel.

## Decision

- **Symmetric inside Ambar.** Whatever Ambar signs and checks itself uses HMAC-SHA256 with its own key of at least 256 bits and a key id, as preview URLs do. Sessions and links stay opaque random 256-bit tokens, stored as SHA-256. No JWTs or other self-contained signed tokens.
- **An allowlist of primitives.** The API's code may import only `crypto/rand`, `crypto/sha256`, `crypto/sha512`, `crypto/sha3`, `crypto/hmac`, `crypto/subtle`, `crypto/hkdf`, `crypto/aes` with `crypto/cipher` (AES-256-GCM only), `crypto/mlkem`, `crypto/mldsa`, `crypto/hpke` (ML-KEM suites only) and `golang.org/x/crypto/argon2`. `math/rand` only adds jitter. `TestCryptoStaysPostQuantum` (`apps/api/crypto_test.go`) enforces this list.
- **Public-key cryptography is post-quantum.** Use it only when a third party must verify or encrypt without holding our key, for example a Worker verifying preview URLs:
  - signatures with ML-DSA-65 (`crypto/mldsa`);
  - encryption to a public key with HPKE `MLKEM768X25519`.

  Each use needs its own decision naming the verifier.
- **Encryption, when a field needs it.** AES-256-GCM with a random nonce, the key id stored next to the ciphertext and a key used for nothing else. Today Ambar encrypts nothing itself: R2 and the VPS disk encrypt at rest.
- **Passwords, if the owner ever turns them on.** Argon2id with m = 19 MiB, t = 2, p = 1 and a 16-byte random salt per password.
- **Secrets** are at least 32 random bytes and used for one purpose each, so each rotates alone.
- **TLS keeps Go's defaults:** `go 1.26` or later in `go.mod`, which offers X25519MLKEM768, SecP256r1MLKEM768 and SecP384r1MLKEM1024. No `CurvePreferences`, `InsecureSkipVerify` or `GODEBUG=tlsmlkem=0`; `TestTLSDefaultsArePostQuantum` checks `go.mod`. What the VPS needs is in [Secure the VPS](../how-to/secure-the-vps.md).
- **Protocols we don't choose** follow their own rules: Stripe webhooks and R2's SigV4 (HMAC-SHA256), PKCE (S256), WebPKI certificates. A provider that requires a curve needs a decision before its code lands. Sign in with Apple, for example, requires an ES256 client secret.

## Consequences

- A break of elliptic curves, or a quantum computer, exposes no secret Ambar's own code keeps or signs. What remains is in TLS and in providers' protocols, which this decision tracks rather than owns.
- The cost is negligible (Apple M-series, one core):

  | Operation | Time |
  | --- | --- |
  | HMAC-SHA256 of a code | 0.2 µs |
  | SHA-256 of a token | 38 ns |
  | AES-256-GCM | 8.8 GB/s |
  | ML-KEM-768 encapsulation | 22 µs |
  | ML-DSA-65 verification | 76 µs |
  | ML-DSA-65 signature | 287 µs |
  | Argon2id at the parameters above | 15 ms and 19 MB |

- Moving preview verification to a Worker means either the Worker holds the HMAC key or it verifies ML-DSA. Check that the Workers runtime supports ML-DSA before choosing the second option; Ed25519 is no longer an option.
- A new primitive is a change to `allowedCrypto` and to this decision, in the same pull request.

## Options considered

- **Replace SHA-256 with SHA-512 or SHA-3 everywhere:** no real gain for 256-bit random tokens, and it means migrating `token_hash` columns. SHA-384 and SHA-512 stay allowed where a protocol or a policy asks for them.
- **A slow hash (Argon2id) for the 6-digit codes:** a million codes take hours even at 15 ms each, so it doesn't protect them. The key (`AUTH_SECRET`), the 10-minute expiry and the 5 attempts do. It would also cost 15 ms and 19 MB per attempt, an easy way to exhaust the server.
- **Ed25519-signed preview URLs or JWT sessions:** both rely on curves flagged by the advisory, and JWTs can't be revoked ([0004](0004-passwordless-auth-and-sessions.md)).
