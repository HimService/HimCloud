package protocol

import "context"

const CmdMirror = "protection.upload.v1"
const CmdVault = "protection.vault.v1"

type VaultRequest struct {
	Digest, URL, Pool, Source string
	Prune                     bool
	Size                      int64
	Encrypted                 bool
	Mbps                      int
	VerifyOnly                bool
	RestoreTest               bool
}
type VaultClient interface {
	Vault(context.Context, VaultRequest) (int64, error)
}
