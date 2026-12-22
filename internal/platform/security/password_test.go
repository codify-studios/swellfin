package security

import "testing"

func TestPasswordHashing(t *testing.T) {
	password := "my-long-test-password"

	hash, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}

	if hash == password {
		t.Fatal("password was not hashed")
	}

	valid, err := VerifyPassword(password, hash)
	if err != nil {
		t.Fatal(err)
	}

	if !valid {
		t.Fatal("valid password was rejected")
	}

	valid, err = VerifyPassword("incorrect-password", hash)
	if err != nil {
		t.Fatal(err)
	}

	if valid {
		t.Fatal("invalid password was accepted")
	}
}

func TestShortPassword(t *testing.T) {
	_, err := HashPassword("short")

	if err != ErrPasswordTooShort {
		t.Fatal("short password was not rejected")
	}
}
