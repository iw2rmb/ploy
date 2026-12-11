#!/bin/sh

# Rekor can exhaust the client's request retries for one artifact while accepting others.
for delay in 5 10; do
    cosign sign-blob "$@" && exit 0
    printf 'Cosign signing failed. Retrying in %s seconds.\n' "$delay" >&2
    sleep "$delay" || exit 1
done
exec cosign sign-blob "$@"
