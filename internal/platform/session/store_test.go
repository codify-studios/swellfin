package session

import (
	"bytes"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/valkey-io/valkey-go"
)

func TestValkeyStore(t *testing.T) {
	url := os.Getenv("SWELLFIN_TEST_VALKEY_URL")

	if url == "" {
		t.Skip("SWELLFIN_TEST_VALKEY_URL is not set")
	}

	options, err := valkey.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}

	client, err := valkey.NewClient(options)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	store := NewValkeyStore(client)

	token := uuid.NewString()
	data := []byte{0, 1, 2, 255}

	defer func() {
		if err := store.Delete(token); err != nil {
			t.Error(err)
		}
	}()

	err = store.Commit(
		token,
		data,
		time.Now().Add(time.Minute),
	)
	if err != nil {
		t.Fatal(err)
	}

	result, found, err := store.Find(token)
	if err != nil {
		t.Fatal(err)
	}

	if !found {
		t.Fatal("session not found")
	}

	if !bytes.Equal(result, data) {
		t.Fatal("session data does not match")
	}

	if err := store.Delete(token); err != nil {
		t.Fatal(err)
	}

	_, found, err = store.Find(token)
	if err != nil {
		t.Fatal(err)
	}

	if found {
		t.Fatal("session still exists")
	}
}
