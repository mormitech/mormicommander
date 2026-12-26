package netbrowse

import (
	"errors"
	"syscall"
	"testing"
)

// A share the server refuses asks for another user in the app; a server that wants a sign-in still gets macOS's own
// window when no user name is known, and so does any other trouble.
func TestQuietError(t *testing.T) {
	pat := Creds{User: "pat", Password: "pw"}
	for _, x := range []struct {
		err  error
		c    Creds
		want error
	}{
		{syscall.EACCES, Creds{}, ErrRefused},
		{syscall.EACCES, pat, ErrRefused},
		{syscall.EAUTH, pat, ErrAuth},
		{syscall.EAUTH, Creds{}, nil},
		{syscall.EHOSTUNREACH, pat, nil},
	} {
		if got := quietError(x.err, x.c); got != x.want {
			t.Errorf("quietError(%v, %q) = %v, want %v", x.err, x.c.User, got, x.want)
		}
	}
	if !errors.Is(ErrRefused, ErrAuth) {
		t.Error("ErrRefused must ask for a user name and password like ErrAuth")
	}
}
