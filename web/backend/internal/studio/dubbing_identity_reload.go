package studio

import (
	"errors"
	"io"
	"os"
	"strings"
)

// qualificationMTLSIdentity is configured only by the private qualification
// supervisor. Each call rereads the token, CA and certificate files; no
// credentials are stored in job data or emitted in errors.
type qualificationMTLSIdentity struct {
	Address, Socket                      string
	TokenFile, CAFile, CertFile, KeyFile string
}

func (i qualificationMTLSIdentity) client() (*IsolatedClient, error) {
	if (i.Address == "") == (i.Socket == "") || i.TokenFile == "" || i.CAFile == "" || i.CertFile == "" || i.KeyFile == "" {
		return nil, errors.New("Identité de qualification indisponible")
	}
	f, err := os.Open(i.TokenFile)
	if err != nil {
		return nil, errors.New("Identité de qualification indisponible")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(data) > 4096 {
		return nil, errors.New("Identité de qualification invalide")
	}
	token := strings.TrimSpace(string(data))
	if len(token) < 32 {
		return nil, errors.New("Identité de qualification invalide")
	}
	if i.Socket != "" {
		return NewIsolatedMTLSUnixClient(i.Socket, token, i.CAFile, i.CertFile, i.KeyFile)
	}
	return NewIsolatedMTLSClient(i.Address, token, i.CAFile, i.CertFile, i.KeyFile)
}
