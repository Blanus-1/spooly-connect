package puffer

import "os"

func writeDatei(pfad, inhalt string) error {
	return os.WriteFile(pfad, []byte(inhalt), 0o600)
}
