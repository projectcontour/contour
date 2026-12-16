## Reject permitInsecure routes with JWT verification or authorization

JWT verification and virtual host authorization are only supported on TLS, so they were never applied to `permitInsecure` routes over plain HTTP.
HTTPProxies with this combination are now rejected instead of silently accepted.
To serve the route over HTTP without them, set `jwtVerificationPolicy.disabled` and `authPolicy.disabled` on the route.
