# Security policy

## Reporting a vulnerability

Please keep vulnerability details out of public issues, discussions, and pull requests.

Use **Security → Report a vulnerability** on the GitHub repository when private reporting is enabled. If that option is unavailable, contact a maintainer privately using a contact method listed on their GitHub profile. If no private channel is listed, open an issue asking for one and omit technical details.

Include the affected version or commit, operating system, impact, and the smallest reproduction you can provide with a test account and synthetic data. Remove API tokens, authorization headers, private URLs, customer names, and timesheet details.

## If a token was exposed

Revoke the token in Kimai. Run `kimai auth logout` to remove the local keyring entry, remove the old value from any environment or secret manager, and create a replacement token. Logging out of the CLI alone leaves the server token valid.

## Safe testing

Use a disposable Kimai instance for changes that write data. Automated tests should use the mock keyring and local HTTPS fixtures. Do not send live credentials to test servers or attach a real keyring to an automated test.
