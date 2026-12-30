# ACP v2 Preview schema

The SDK uses the stable v2 artifacts from the `schema-v2.0.0-beta.9` release
at commit `5ae7a2a51d74f0856c2d4264db21bd23ef3c93fd`.
[Upstream release](https://github.com/agentclientprotocol/agent-client-protocol/releases/tag/schema-v2.0.0-beta.9)

| Artifact | SHA-256 |
| --- | --- |
| [schema.json](https://raw.githubusercontent.com/agentclientprotocol/agent-client-protocol/5ae7a2a51d74f0856c2d4264db21bd23ef3c93fd/schema/v2/schema.json) | `3a38d92bc788cf07a8882e2880b5a720ebc836c17c2cb48eea001a6448a7b750` |
| [meta.json](https://raw.githubusercontent.com/agentclientprotocol/agent-client-protocol/5ae7a2a51d74f0856c2d4264db21bd23ef3c93fd/schema/v2/meta.json) | `d8ac4c508773477aac6a406449ebda941e23bdc6f741196da8f907587226e948` |

The Preview package uses handwritten wire types. The root SDK generator uses
the v1 schema in `schema/`.

The draft `token_usage` session update decoder is pinned separately to the
same upstream commit `5ae7a2a51d74f0856c2d4264db21bd23ef3c93fd` draft
artifacts (`schema.unstable.json` and `meta.unstable.json`). Cumulative usage
and v1 draft token usage advertisement stay disabled.
