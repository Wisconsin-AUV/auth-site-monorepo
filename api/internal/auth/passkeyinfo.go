package auth

import (
	"cmp"
	"context"
	"slices"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/google/uuid"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

type passkeyProvider struct {
	name string
	kind authv1.PasskeyKind
}

const (
	builtIn = authv1.PasskeyKind_PASSKEY_KIND_BUILT_IN
	manager = authv1.PasskeyKind_PASSKEY_KIND_PASSWORD_MANAGER
)

// passkeyProviders names what keeps a passkey by its AAGUID, from
// https://github.com/passkeydeveloper/passkey-authenticator-aaguids. Nothing
// proves a passkey's AAGUID, so it can only be used to describe one.
var passkeyProviders = map[uuid.UUID]passkeyProvider{
	uuid.MustParse("fbfc3007-154e-4ecc-8c0b-6e020557d7bd"): {"Apple Passwords", builtIn},
	uuid.MustParse("dd4ec289-e01d-41c9-bb89-70fa845d4bf2"): {"Apple Passwords", builtIn},
	uuid.MustParse("adce0002-35bc-c60a-648b-0b25f1f05503"): {"Chrome on Mac", builtIn},
	uuid.MustParse("771b48fd-d3d4-4f74-9232-fc157ab0507a"): {"Edge on Mac", builtIn},
	uuid.MustParse("b5397666-4885-aa6b-cebf-e52262a439a2"): {"Chromium", builtIn},
	uuid.MustParse("ea9b8d66-4d01-1d21-3ce4-b6b48cb575d4"): {"Google Password Manager", builtIn},
	uuid.MustParse("d3452668-01fd-4c12-926c-83a4204853aa"): {"Microsoft Password Manager", builtIn},
	uuid.MustParse("08987058-cadc-4b81-b6e1-30de50dcbe96"): {"Windows Hello", builtIn},
	uuid.MustParse("9ddd1817-af5a-4672-a2b9-3e3dd95000a9"): {"Windows Hello", builtIn},
	uuid.MustParse("6028b017-b1d4-4c02-b4b3-afcdafc96bb2"): {"Windows Hello", builtIn},
	uuid.MustParse("53414d53-554e-4700-0000-000000000000"): {"Samsung Pass", builtIn},
	uuid.MustParse("d548826e-79b4-db40-a3d8-11116f7e8349"): {"Bitwarden", manager},
	uuid.MustParse("bada5566-a7aa-401f-bd96-45619a55120d"): {"1Password", manager},
	uuid.MustParse("531126d6-e717-415c-9320-3d9aa6981239"): {"Dashlane", manager},
	uuid.MustParse("b78a0a55-6ef8-d246-a042-ba0f6d55050c"): {"LastPass", manager},
	uuid.MustParse("50726f74-6f6e-5061-7373-50726f746f6e"): {"Proton Pass", manager},
	uuid.MustParse("b84e4048-15dc-4dd0-8640-f4f60813c8af"): {"NordPass", manager},
	uuid.MustParse("0ea242b4-43c4-4a1b-8b17-dd6d0b6baec6"): {"Keeper", manager},
	uuid.MustParse("f3809540-7f14-49c1-a8b3-8f813b225541"): {"Enpass", manager},
	uuid.MustParse("fdb141b2-5d84-443e-8a35-4698c205a502"): {"KeePassXC", manager},
	uuid.MustParse("eaecdef2-1c31-5634-8639-f1cbd9c00a08"): {"KeePassDX", manager},
	uuid.MustParse("a11a5faa-9f32-4b8c-8c5d-2f7d13e8c942"): {"AliasVault", manager},
	uuid.MustParse("b35a26b2-8f6e-4697-ab1d-d44db4da28c6"): {"Zoho Vault", manager},
}

var knownTransports = []protocol.AuthenticatorTransport{
	protocol.USB, protocol.NFC, protocol.BLE, protocol.SmartCard, protocol.Hybrid, protocol.Internal,
}

func describePasskey(p db.Passkey) passkeyProvider {
	if known, ok := passkeyProviders[p.Aaguid]; ok {
		return known
	}
	switch {
	case slices.Contains(p.Transports, string(protocol.Internal)):
		return passkeyProvider{kind: builtIn}
	case slices.ContainsFunc(p.Transports, func(t string) bool { return t != string(protocol.Hybrid) }):
		return passkeyProvider{kind: authv1.PasskeyKind_PASSKEY_KIND_SECURITY_KEY}
	}
	return passkeyProvider{}
}

// passkeyName is what to call a passkey in a list or an email.
func passkeyName(p db.Passkey) string {
	about := describePasskey(p)
	if about.kind == authv1.PasskeyKind_PASSKEY_KIND_SECURITY_KEY {
		return "Security key"
	}
	return cmp.Or(about.name, describeDevice(p.UserAgent))
}

func PasskeyToProto(p db.Passkey) *authv1.Passkey {
	about := describePasskey(p)
	return &authv1.Passkey{
		Id:         p.ID.String(),
		Provider:   about.name,
		Kind:       about.kind,
		Synced:     p.BackupEligible,
		Device:     describeDevice(p.UserAgent),
		CreatedAt:  timestamp(p.CreatedAt),
		LastUsedAt: timestamp(p.LastUsedAt),
	}
}

// PasskeyDetails describes a passkey in the audit log.
func PasskeyDetails(p db.Passkey) map[string]any {
	return map[string]any{"passkey": passkeyName(p), "added from": describeDevice(p.UserAgent)}
}

func ListPasskeys(ctx context.Context, q *db.Queries, owner uuid.UUID) ([]*authv1.Passkey, error) {
	rows, err := q.ListPasskeys(ctx, owner)
	if err != nil {
		return nil, rpc.Internal(err, "list passkeys")
	}
	out := make([]*authv1.Passkey, len(rows))
	for i, p := range rows {
		out[i] = PasskeyToProto(p)
	}
	return out, nil
}
