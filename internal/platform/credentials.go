// Package platform provides native credential storage, file locking and media tool access.
package platform

const keyService = "local.lecturewave.desktop"

// Credentials uses the native credential store under a stable service name.
type Credentials struct{}

func (Credentials) ReadKey(account string) (string, error) {
	raw, err := readKey(account)
	return string(raw), err
}
