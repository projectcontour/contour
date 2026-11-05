Envoy cluster and TLS secret names now include a SHA-256 hash of the full namespace, name and settings, so two different clusters or secrets can no longer share a name.
The names shown in the Envoy admin interface change once after upgrading. Cluster statistics keep their names.
If Envoy keeps running during the upgrade, some requests can briefly fail with 503 and existing connections are drained.
