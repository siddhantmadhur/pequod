# Security Policy

Thank you for helping keep Pequod and its users safe.

## Supported Versions

Pequod is currently pre-1.0. Security fixes are applied only to the `main` branch until `v1.0.0` is released, at which point formal versioned support will begin.

| Version | Supported |
| --- | --- |
| `main` (latest development) | :white_check_mark: Yes |
| Older commits / snapshots | :x: No |

## Reporting a Vulnerability

**Please do not report security vulnerabilities through public GitHub issues, discussions, or pull requests.**

Instead, report vulnerabilities privately using [GitHub Private Vulnerability Reporting](https://github.com/siddhantmadhur/pequod/security/advisories/new).

To help us triage and reproduce the issue quickly, please include as much of the following as possible:

- A clear description of the vulnerability and its potential impact
- Step-by-step instructions or a proof of concept to reproduce the issue
- The commit hash or version tested and relevant environment details (OS, Go version, Docker vs. native build)
- Any suggested mitigations or fixes, if known

## Response & Disclosure Process

Pequod is maintained on a best-effort volunteer basis. We aim to follow these target timelines:

- **Acknowledgment:** Within **5 business days** of receiving your report
- **Status updates:** At least every **14 days** while the report is being investigated or fixed
- **Coordinated disclosure:** We follow a **90-day** coordinated disclosure window from the initial report (which may be extended by mutual agreement if a fix is actively in progress)

Once a vulnerability is confirmed and a fix is ready:

1. We will prepare and verify the patch privately through the GitHub Security Advisory workspace.
2. We will publish a GitHub Security Advisory detailing the issue, affected versions, and remediation steps.
3. For confirmed **high** or **critical** severity vulnerabilities, we will request a CVE identifier through GitHub.

## Scope

### In Scope

- Vulnerabilities in Pequod's server, APIs, authentication and authorization controls, media/file handling, and embedded web UI maintained in this repository.

### Out of Scope

- Issues requiring already-privileged administrator access or local host compromise
- Deployment misconfigurations or insecure operating environments (for example, exposing an instance over unencrypted HTTP without a reverse proxy)
- Vulnerabilities in third-party upstream tools, libraries, or external clients unless directly caused by how Pequod invokes or integrates them
- Social engineering, physical attacks, or automated scanner findings without a demonstrated security impact

## Good-Faith Research & Recognition

- **Good-faith guidelines:** Only test against Pequod instances that you own or have explicit permission to test. Avoid actions that could compromise third-party data, disrupt services, or violate user privacy. We will not pursue legal action against researchers who conduct good-faith testing and report findings in accordance with this policy.
- **Recognition:** With your permission, we will credit you in the published GitHub Security Advisory and release notes (you may also remain anonymous if you prefer).
- **No bug bounty:** Pequod is a free, open-source project and does not currently offer monetary rewards or a bug bounty program.
