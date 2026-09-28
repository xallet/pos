# Ingress provider boundary

Status: headless backend design boundary

Xallet's headless control plane can route an Entity ingress today. It does not
embed an ACME client, a public DNS client, or a cloud certificate account in
`xalletd`.

## Ownership

`xalletd` owns the durable and security-sensitive control-plane facts:

- the Entity ingress declaration (`hostname`, path, target capability, and
  TLS policy);
- grants, approvals, audit events, and the selected Package identity;
- route leases and healthy Load selection; and
- the safe certificate and DNS status exposed to clients.

Organizer Packages own provider mechanics:

| Package capability | Responsibility | Must not return |
| --- | --- | --- |
| `ingress.certificate.provision` | issue, renew, or revoke a certificate for an approved hostname | private keys, ACME account keys, challenge tokens, or provider credentials |
| `ingress.dns.manage` | create, verify, and remove the DNS record needed for an approved hostname | API tokens, account identifiers, or unrelated DNS records |

These are independent Packages. A deployment may select an ACME/DNS Package,
a platform certificate manager, or no provider at all. Operator-provided
`XALLET_TLS_CERT_FILE` and `XALLET_TLS_KEY_FILE` remain a valid local mode.

## Invocation flow

```text
Entity ingress declaration
        |
        v
xalletd validates hostname, grant, approval, and Package selection
        |
        +--> DNS Organizer Package: ensure/remove record
        |
        +--> Certificate Organizer Package: issue/renew/revoke certificate
        |
        v
xalletd stores status and a secret-manager reference
        |
        v
the ingress gateway applies the approved TLS and routing state
```

The typed provider payload is defined by
`github.com/xallet/xallet/protocol/ingress` (`xallet.ingress.v1`) and is carried through the
versioned `xallet.plugin.v1` `reconciliation` and `action` surfaces. Requests
carry the Entity, ingress, Node, approval, capability, and deadline context.
Secret values stay in the host secret manager or the Package process
environment; they never appear in normal plugin payloads, SQLite records,
audit events, or API responses.

The certificate Package may return a secret reference that xalletd can bind to
its TLS listener. The DNS Package may return only normalized record status and
safe provider-neutral identifiers. The kernel never interprets ACME challenges,
DNS provider APIs, wildcard rules, or cloud account semantics.

## Failure and safety rules

- A hostname is not advertised as ready until DNS and certificate requirements
  report ready, unless the ingress explicitly uses operator-provided TLS or an
  optional TLS policy.
- Renewal is a durable operation and can be retried idempotently after a
  daemon restart.
- A failed or removed Package cannot silently retain an active route. The
  ingress remains blocked or falls back only to an explicitly declared local
  certificate mode.
- Entity DNS is not inferred from a Pocket YAML file. A public DNS record needs
  an explicitly selected DNS Organizer Package and an approved action.
- The current `/api/ingress` proxy is deliberately limited to operator-provided
  listener TLS. Adding automatic issuance is a Package implementation task,
  not a reason to add provider code to `xalletd`.

## Deferred implementation

The protocol and ownership boundary are defined, but the repository does not
yet ship a certificate or public-DNS Organizer Package. Implementing one is a
separate component project under `pkg/backend/components/organizers/`, with a
registry manifest selecting its driver and the normal Package IPC/RPC
contract. Until then, headless deployments should use operator-managed
certificates and DNS, or keep ingress private to the control listener.
