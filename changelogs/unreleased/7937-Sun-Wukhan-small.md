HTTPProxy retry policies now reject a retry count above the uint32 range instead of silently wrapping, so a count of 4294967296 no longer disables retries by wrapping to zero.
