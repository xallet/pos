# HTTP Delivery Worker Package

`http-delivery` is the generic event-consumer Worker for signed outbound HTTP
deliveries. It receives a bounded `xallet.delivery.v1` request only after the
kernel has selected a route, signed the privacy-filtered envelope, admitted
the Worker action, and obtained a Host Broker permit for the exact destination.

The Worker does not receive a private key, route database, approval record, or
target response body. It makes one non-redirecting POST request and returns
only a status code, retryability, and a bounded safe message. Its default HTTP
client does not inherit ambient proxy configuration, so the permitted endpoint
cannot be silently replaced by a proxy destination. The kernel keeps queue
claiming, retries, audit, endpoint health, and durable delivery state.
