HTTPProxy CORS maxAge values are now validated: a negative corsPolicy.maxAge is rejected as invalid instead of being forwarded to Envoy as a negative Access-Control-Max-Age.
