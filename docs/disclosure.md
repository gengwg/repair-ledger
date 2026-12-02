# Disclosure and data rules

The private review repository and any later public repository follow the same rules.

## Never commit operational or private information

Do not add:

- real organization, customer, facility, cluster, vendor or employee identities;
- real hostnames, node names, asset IDs, serials, UUIDs, ticket IDs or topology;
- credentials, cookies, tokens, private keys or non-public endpoints;
- proprietary source, documentation, diagrams, logs or data;
- private issue, review, chat or incident content.

This applies to file contents, filenames, commit messages, repository metadata, issues, pull requests, screenshots, generated images and binary metadata.

Public industry references in `docs/concept.md` are intentional citations to published material. They are not operational data, integrations, endorsements or dependencies.

## Synthetic data convention

Use obviously synthetic identities such as `example-site-a`, `example-vendor`, `CHASSIS-EXAMPLE-001` and `ticket-1001`. HTTP examples must use reserved `.example` hostnames. Runtime examples target only loopback.

## Review gates

Before the first private push:

1. run the complete tests and real-browser acceptance flows;
2. scan every tracked file and all commit messages;
3. inspect generated assets and repository metadata;
4. run a caller-supplied private-term denylist without committing it;
5. obtain independent whole-branch review.

Before changing the private repository to public, a human must review the complete contents, git history, MIT license, test/browser evidence and disclosure results again, then explicitly approve public visibility. Private hosting is not an intermediate disclosure exemption.

`scripts/check-disclosure.sh` provides mechanical checks, but no scanner can prove that text is free of private context. Human review remains required.
