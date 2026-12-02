package admin

import "testing"

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(hash, "correct horse battery staple") {
		t.Fatal("valid password did not verify")
	}
	if VerifyPassword(hash, "wrong") {
		t.Fatal("wrong password verified")
	}
	if VerifyPassword("not-a-hash", "x") {
		t.Fatal("malformed hash verified")
	}
	if VerifyPassword("$argon2id$v=19$m=0,t=1,p=4$AA$AA", "x") {
		t.Fatal("zero memory hash verified")
	}
}
