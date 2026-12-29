# Security checklist

gokit is a library. Each item names the check that proves it; a change that touches the area keeps the check passing and extends it for new behavior. Items without a check here are not claimed. Threats and defaults are in the [security model](../docs/security-model.md).

## Identity and access

| Item | Proof |
| --- | --- |
| JWT verification rejects `alg: none` and algorithm confusion | `TestSecurityNoneAndConfusedAlgorithmsRejected` in [`auth/jwt`](../auth/jwt/security_test.go) |
| OIDC verification rejects unsupported or mismatched algorithms and nonce mismatches | `TestVerifier_Verify_UnsupportedAlg`, `TestVerifier_Verify_AlgMismatchWithJWK`, `TestVerifier_VerifyExpectedRejectsNonceMismatch` in [`auth/oidc`](../auth/oidc/) |
| Password verification refuses hostile cost parameters before running the KDF | `TestArgon2VerifyRejectsHostileParameters` in [`auth/password`](../auth/password/) |
| Malformed API keys are rejected before the store is queried, and rotation grace is bounded | `TestValidateKeyRejectsMalformedKeysBeforeTheStore`, `TestRotateKeyGraceBoundaries` in [`auth/apikey`](../auth/apikey/) |
| Browser sessions require CSRF on unsafe requests and reject ambiguous credentials | `TestHTTPSessionResponseAndUnsafeCSRF`, `TestLoginRejectsAmbiguityBeforePasswordVerification` in [`auth/session`](../auth/session/); `make auth-integration` over real HTTPS |
| Authorization denies unmatched requests | `TestSecurity_DefaultDeny_UnknownSubject`, `TestEngine_DefaultDeny` in [`authz`](../authz/) |

## Network

| Item | Proof |
| --- | --- |
| The outbound endpoint policy checks every resolved address at dial and classifies special-purpose ranges | `TestEndpointPolicyChecksEveryDNSAnswerAtDial`, `TestEndpointPolicyClassifiesSpecialPurposeAddresses` in [`security`](../security/) |
| Redirects under an endpoint policy are refused, or follow only granted safe reads without leaking credentials | `TestEndpointRedirectKeepsCredentialsOnlyWhileOnTheOrigin` in [`httpclient`](../httpclient/); `TestEndpointPolicyRefusesRedirectBeforeCredentialRedispatch` (`make test-integration`) |
| TLS defaults to 1.2 or newer and gRPC rejects older floors | `TestTLS_DefaultMinVersion_Is12` in [`security`](../security/), `TestValidate_RejectsLegacyTLSFloor` in [`grpc`](../grpc/) |
| Kafka and NATS require TLS unless a development opt-in is set; NATS rejects credentials in URLs | `TestConfigValidateRejectsPlaintextWithoutDevOptIn` in [`messaging/kafka`](../messaging/kafka/), `TestConfigValidateRejectsURLCredentialsAndPlaintext` in [`messaging/nats`](../messaging/nats/) |

## Untrusted input

| Item | Proof |
| --- | --- |
| Archive extraction rejects traversal and links and enforces size and entry limits | `TestExtractTarGzRejectsSlip`, `TestExtractZipRejectsSymlink`, `TestExtractZipEnforcesByteLimit` in [`fs`](../fs/) |
| Confined paths reject lexical and symlink escapes | `TestConfinePathRejectsLexicalTraversalEscape`, `TestConfinePathRejectsSymlinkParentEscape` in [`fs`](../fs/) |
| Query identifiers are validated before they reach SQL | `TestIsSafeIdentifier_Invalid`, `FuzzIsSafeIdentifier` in [`database/query`](../database/query/) |
| Request and response bodies are bounded | `TestGinBodySizeLimit` in [`server/middleware`](../server/middleware/), `TestMaxResponseBytes_RejectsOversizeBufferedBody` in [`httpclient`](../httpclient/) |
| Subprocess arguments are never interpreted by a shell | `TestRunNoShellInjection` in [`process`](../process/) |
| Parsers and decoders of untrusted input have fuzz targets | `make fuzz` (CI `Fuzz` jobs) |

## Data protection

| Item | Proof |
| --- | --- |
| Authenticated encryption rejects tampered ciphertext | `TestTamperedCiphertext_FlipBit`, `FuzzDecryptRejectsTamperedPayload` in [`encryption`](../encryption/) |
| Logs mask sensitive field names and token values | `TestMaskValue_*` in [`logging`](../logging/) |
| Configuration secrets are redacted when printed | `TestAuthConfig_RedactsSecrets` in [`httpclient`](../httpclient/), `TestHasherConfigRedactsPepper` in [`auth/apikey`](../auth/apikey/) |

## AI and tools

| Item | Proof |
| --- | --- |
| `tool.Registry.Call` validates input and denies destructive tools without approval | `TestRegistry_Call_RejectsInvalidInput`, `TestRegistry_Call_DestructiveDeniedByDefault` in [`tool`](../tool/) |
| MCP Streamable HTTP rejects disallowed origins | `TestNewStreamableHTTPOptionsRejectsBadOrigin`, `TestStreamableHTTPHandlerBadOrigin` in [`mcp`](../mcp/) |
| Model-file metadata is parsed under limits | `TestParseStopsAtLimitsWithPartialFacts` in [`modelhub/gguf`](../modelhub/gguf/) |

## Supply chain and release

| Item | Proof |
| --- | --- |
| No known reachable vulnerabilities in dependencies | `make vuln` (CI `Security`) |
| Dependency licenses are on the allow-list | `make licenses` (CI `Licenses`) |
| No secrets in history or staged changes | `make secrets`, Git hooks |
| Workflows pin actions by SHA, limit permissions, and keep checkout credentials only where a job pushes | `make actionlint zizmor` |
| Pinned repository tools have no known moderate or worse vulnerabilities | `make tools-audit` |
| Agent hooks deny history rewrites and hook bypasses | `make guard-test` |
| Git runs against its own directory even when a hook exports `GIT_DIR` | `TestInheritedRepositoryVarsDoNotRedirectGit` in [`git`](../git/), `make script-test` |
| Release checksums are signed and provenance is attested | cosign verification and attestation in [`release-artifacts.yml`](workflows/release-artifacts.yml) |

Publishing runs only through the `release` GitHub environment. The repository owner must configure that environment with required reviewers and a `main`-only deployment rule; no check here proves it.
