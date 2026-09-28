# Xallet Application Gateway Organizer Package

`xallet.io/application-gateway` owns native listener and private TCP
forwarding mechanics for declared Pocket application routes. The initial
contract accepts HTTP, WebSocket, and raw TCP routes; UDP remains unavailable
until the Organizer has a real UDP forwarding implementation. It receives the
typed `xallet.gateway.v1` lifecycle contract over persistent Package IPC.

The kernel owns Pocket planning, approvals, route leases, public URL
projection, and all durable state. The Package receives only the selected
service endpoint, visibility, replica count, and concrete or requested port
numbers. It does not receive a container-native identifier, hostname,
credential, route content, or kernel database access.

The lifecycle is deliberately split:

1. `prepare` validates application-scoped listener permits, holds each ingress
   listener, and returns the concrete listener and private upstream ports.
2. The kernel persists those ports and starts the selected Container Manager
   with the private endpoints.
3. `activate` receives fresh exact loopback `host.network.connect` permits.
   The Package validates the matching permit immediately before every upstream
   dial. An expired permit fails that connection closed until reconciliation
   refreshes the activation.

Connection observations contain only the declared application, service,
endpoint, visibility, transition kind, and time. Source addresses and private
upstream targets stay inside the Package process; the kernel applies its own
closed audit-selection and privacy projection before persistence.

`0.0.0.0` is not a generic Package privilege. It is accepted only for a
`host.network.listen` intent with `scope: application`, a gateway-specific
capability context, and a bound Pocket/Item identity. The Host Broker rejects
all other implicit all-interface listeners.
