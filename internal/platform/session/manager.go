package session

import (
	"net/http"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/valkey-io/valkey-go"
)

const UserIDKey = "user_id"

func New(
	client valkey.Client,
	secureCookie bool,
) *scs.SessionManager {
	manager := scs.New()

	manager.Store = NewValkeyStore(client)

	manager.Lifetime = 24 * time.Hour
	manager.IdleTimeout = 2 * time.Hour

	manager.Cookie.Name = "swellfin_session"
	manager.Cookie.Path = "/"
	manager.Cookie.HttpOnly = true
	manager.Cookie.Secure = secureCookie
	manager.Cookie.SameSite = http.SameSiteLaxMode
	manager.Cookie.Persist = false

	return manager
}
