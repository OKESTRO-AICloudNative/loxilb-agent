# Security Policy

## Supported Versions

Security fixes target `main` until the first stable release. After that
release, patch targets are based on CVSS v3.0.

| CVSS v3.0 | Supported Versions                        |
| --------- | ----------------------------------------- |
| 9.0-10.0  | Stable releases within the previous three months |
| 4.0-8.9   | Most recent stable release                |

Maintainers assess lower-scoring and unscored reports individually.

## Reporting a Vulnerability

Report suspected security vulnerabilities privately to
**[loxilb-devel@netlox.io](mailto:loxilb-devel@netlox.io)** with
`[loxilb-agent security]` in the subject. Keep vulnerability details out
of public issues and pull requests. Include the affected revision, relevant
Linux and GPU environment details, and a minimal reproduction with secrets
and workload data removed.

We aim to acknowledge reports within 48 hours. For confirmed issues, the
maintainers will coordinate remediation and disclosure with the reporter.
