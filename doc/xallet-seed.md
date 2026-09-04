# Xallet Seed v1

An Entity is owned by a deterministic recovery seed. The recovery seed is the
portable root of an Entity's authority; it is not a password for an exported
file and it is never stored in Xallet's control plane.

## User recovery flow

When someone creates an Entity, Xallet generates 240 bits of entropy and
encodes it as a 24-word **Xallet Seed Phrase**. Xallet shows those words once
and asks the person to back them up before continuing. This is an
Xallet-specific codec, not a BIP-39 mnemonic.

Someone can instead restore an Entity by entering their existing 24-word
Xallet recovery phrase and, if they chose one, its optional recovery passphrase.
The passphrase is a second factor for the phrase. Xallet does not store it and
cannot recover it.

The recovery phrase is a bearer secret. It must not be pasted into chat, email,
cloud notes, issue trackers, telemetry, or logs. A phrase that protects
cryptocurrency should not be reused for Xallet.

## Self-describing recovery

The phrase is accompanied by a non-secret **Xallet recovery kit**. The kit is a
portable JSON descriptor containing:

- `schema: xallet.seed.v1`;
- phrase encoding and word count;
- derivation scheme;
- Entity, Profile, and initial managing Identity IDs;
- public Entity and owner keys;
- the seed-signed coordinator Main-peer certificate; and
- an Entity fingerprint.

The kit identifies what a recovery phrase is for and lets a client verify it is
restoring the expected Entity. It deliberately contains no phrase, seed,
private key, account credential, or passphrase. The phrase—not the kit—is what
proves ownership.

## Derivation contract

`xallet.seed.v1` packs a version/policy header, root entropy, and an
Xallet-specific checksum into 24 English words. The header records the schema
version and whether the original phrase requires a recovery passphrase. The
word vocabulary is only a human transcription aid; Xallet does not use BIP-39
packing, checksums, or seed derivation.

Xallet mixes the root entropy and optional recovery passphrase into a
domain-separated root, then uses hardened Ed25519 derivation. It does not use
BIP-44's cryptocurrency account/change/address layout.

The v1 root is:

```text
m / 1480670284' / entity-index' / branch'
```

`1480670284` is the `XALL` purpose namespace. `entity-index` is `0` for the
first Entity. Branches currently assigned by v1 are:

| Branch | Role |
| --- | --- |
| `0'` | Entity authority public key and stable Entity ID |
| `1'` | initial managing Identity public key and stable Identity ID |

All children are hardened. This prevents a public branch from deriving private
descendants. Future
branches may be added only with a documented schema version and must never
change an existing branch meaning.

Xallet derives stable Entity/Profile/Identity IDs from the relevant public
branches. Runtime peers continue to use independent, platform-protected local
signing keys. During creation or recovery, the Entity branch signs an
`xallet.entity-peer-authority.v1` certificate over the local Main peer's ID,
role, public key, and issue time. That peer becomes the Entity coordinator.
The certificate is public and durable; the derived private Entity key is
cleared from memory with the recovery seed after setup.

This separates two kinds of authority: the recovery phrase proves ultimate
Entity ownership, while the certified Main-peer key performs ordinary runtime
signing. Paired Sync and Link peers are delegated through the coordinator's
authenticated pairing flow rather than requiring the recovery phrase to remain
online.

## Legacy recovery

Existing `xallet.entity.recovery.v1` passphrase-encrypted bundles remain
readable for recovery of previously created local Entities. New Entities never
create them. New user interfaces create and restore `xallet.seed.v1` Entities.
