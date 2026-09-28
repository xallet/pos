# Link Package Contract

Link is a generic capability surface for a Link peer. It is not a browser
protocol. A browser extension, editor integration, mobile surface, or another
client can implement Link by publishing a Package context and translating its
own commands at the edge.

## Kernel boundary

The kernel knows only:

- the trusted Link node;
- the observed Package that owns the context;
- an opaque context ID;
- declared capability strings;
- Pocket Item bindings and approvals; and
- opaque command payloads and results.

The kernel does not know the provider's application, command names, profile
model, local APIs, or payload schema.

The signed wire contract is `xallet.link.v1` in the public
`github.com/xallet/xallet/protocol/link` package:

- `LINK_CONTEXT_AVAILABLE` announces `{ packageId, contextId, capabilities }`;
- `POST /api/link/commands/poll` claims commands for one context; and
- `POST /api/link/commands/results` completes a claimed command.

The kernel validates the Link node's trust, freshness, Package membership,
binding, approval, capability membership, signature, and payload shape. It
does not validate a provider-specific command inside the payload.

## Package-owned edge behavior

A concrete Link Package owns:

- mapping its local context to an opaque context ID;
- publishing the generic availability event;
- interpreting capabilities and command payloads;
- executing the provider operation; and
- translating the provider result back into the generic result envelope.

For example, the browser Package may map `browser.tabs` to browser APIs. That
mapping belongs in the browser extension/Package and can be replaced without
changing xalletd or the Link stores.
