ContourConfiguration validation now rejects out-of-range port values (negative or above 65535) instead of letting them fail later at bind or bootstrap time.
