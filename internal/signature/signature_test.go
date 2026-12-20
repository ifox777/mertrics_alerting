package signature

import "testing"

func TestSign(t *testing.T) {
	tests := []struct {
		name string
		data string
		key  string
		want string
	}{
		{"message", "The quick brown fox jumps over the lazy dog", "key", "f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8"},
		{"empty body", "", "key", "5d5d139563c95b5967b9bd9a8c9b233a9dedb45072794cd232dc1b74832607d0"},
		{"binary body", "\x00\xff\x01", "key", "5585c05c7339ba48de28bc6b0584e1bca359a0b6fd3cdb95cd47332b6820a52b"},
		{"different key", "The quick brown fox jumps over the lazy dog", "other", "f1ceb2ae30d9ae1bb4259f1a41bfa3cb1d6266a1fe2f860e7cdbcc0973bffbb8"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Sign([]byte(tt.data), tt.key); got != tt.want {
				t.Fatalf("Sign() = %q, want %q", got, tt.want)
			}
		})
	}
}
