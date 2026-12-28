package auth

import "testing"

func TestVerifyPassword(t *testing.T) {
	h := HashPassword("正確的密碼")
	if h == HashPassword("正確的密碼") {
		t.Error("hashes must be salted")
	}
	if ok, err := verifyPassword("正確的密碼", h); !ok || err != nil {
		t.Errorf("right password: %v %v", ok, err)
	}
	if ok, err := verifyPassword("錯誤的密碼", h); ok || err != nil {
		t.Errorf("wrong password: %v %v", ok, err)
	}
	for _, bad := range []string{"", "plain", "$argon2id$v=19$m=1,t=0,p=1$AAAA$AAAA", "$argon2id$v=19$m=19456,t=2,p=1$AAAA$"} {
		if ok, err := verifyPassword("x", bad); ok || err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
