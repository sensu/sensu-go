# Security Policy

## Supported Versions

Security fixes are released on the latest minor release line of Sensu Go. Users running earlier releases should upgrade to the latest supported version.

| Version | Supported |
| --- | --- |
| 6.16.x | :white_check_mark: |
| < 6.16.0 | :x: |

## Reporting a Vulnerability

Please **do not** open a public GitHub issue for suspected security vulnerabilities.

Instead, report vulnerabilities privately through either of the following channels:

- **GitHub Private Vulnerability Reporting (preferred):** Submit a confidential report via [GitHub Security Advisories](https://github.com/sensu/sensu-go/security/advisories/new).
- **Email:** Send details to [security@sumologic.com](mailto:security@sumologic.com) with `Sensu Go` in the subject line.

To help us triage and resolve reports quickly, please include:

- Affected Sensu Go edition (OSS or Commercial) and component (`sensu-backend`, `sensu-agent`, `sensuctl`, web UI, etc.)
- Affected version(s)
- Reproduction steps, configuration details, or a minimal proof of concept
- Expected impact and any known workarounds

We will acknowledge receipt of your report and coordinate investigation, remediation, and disclosure timelines privately.

## Security Advisories and Release Notes

- **Confirmed product vulnerabilities:** Published on the [Sensu Go GitHub Security Advisories](https://github.com/sensu/sensu-go/security/advisories) page, including affected edition, component, version range, impact, fixed release, workarounds (when available), and CVE/GHSA identifiers.
- **Release-level security fixes and dependency updates:** Documented in the **Security** section of [CHANGELOG-6.md](CHANGELOG-6.md) and the [Sensu Go Release Notes](https://docs.sensu.io/sensu-go/latest/release-notes/) (including commercial/enterprise-specific fixes). For upstream dependency updates, we note whether the affected functionality is reachable in Sensu Go builds.
