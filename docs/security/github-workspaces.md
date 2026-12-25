# GitHub identity and workspaces (MVP-05)

## Dependency and account flow

MVP-05 requires the supported [GitHub CLI (`gh`)](https://cli.github.com/) installed and available on `PATH`. Authenticate through GitHub CLI's supported device/browser flow, for example `gh auth login --hostname github.com --web --git-protocol https`; follow the CLI prompt to complete sign-in. Altruforge reuses the active `gh` account and verifies it with `gh auth status` and `gh api user`. It reports the account login only. It does not read, copy, print, persist, or mount the token or the `gh` credential store.

The GitHub session is owned by the contributor/GitHub CLI, not Altruforge. `gh auth logout --hostname github.com` is an explicit user action; Altruforge logout must not delete the shared CLI session. Missing `gh` is a dependency failure; revoked authentication, missing access, network failure, and existing forks are distinct outcomes. The adapter redacts process output and never retries account, fork, or Git operations destructively.

GitHub access is limited by behavior to public repositories. A selected repository must have a valid `.altruforge/project.yaml` in its trusted default-branch base with `enabled: true` and a matching `project.repository`. Altruforge checks this before fork creation or contribution branch setup. Private targets are rejected. Authenticated API requests are delegated to `gh api` so the credential remains inside GitHub CLI; Altruforge must not call `gh auth token` or set an API bearer header from the user's session. Fork creation is performed through `gh repo fork` under the contributor's account; upstream collaborator access is not requested. Existing contributor forks are reused and reported, never overwritten.

The workspace is cloned with explicit argument arrays, resolves and records the default branch's immutable Git commit, and creates a local branch at exactly that commit. Fork mode adds the contributor fork as a separate remote; owner mode adds the same-repository publication remote without creating or requiring a fork. Repository paths are handled as filesystem arguments (including spaces and Unicode); no shell command strings are used. GitHub CLI credentials remain in the CLI's existing OS-managed credential store and Git may use the user's configured credential helper when later pushing; neither is copied into the workspace.

## Same-repository owner route (AF-08)

`publication.target: owner` is an explicit opt-in for a public repository owned
by the authenticated individual account. It is not collaborator delegation:
the numeric GitHub user ID returned by `gh api user` must equal the numeric
repository owner ID, the login must agree, and GitHub's effective repository
permissions must include push. Organization-owned repositories, ambiguous
identity, missing permissions, private repositories, and a changed identity
fail closed. The trusted project policy supplies the permitted `branch_prefix`;
the default branch is never a publication target.

Owner mode requires review publication (AF-07). The worker receives no GitHub
credentials and cannot publish. After the immutable result passes verification,
independent review, current-lease validation, and explicit consent, the trusted
publisher re-resolves owner identity and push permission, rejects an existing
branch, and rejects branches covered by active repository rulesets or classic
branch-protection patterns. If GitHub cannot return definitive protection
metadata, publication fails closed. The publisher uses a create-only ref lease
so a branch that appears between preflight and push cannot be updated. It
pushes only the immutable result commit to a new branch under the configured
prefix, then creates or reconciles a Draft PR. There
is no automatic fallback to a contributor fork. The existing fork route remains
the default and retains its ownership and parent-repository checks.

On retry, a pre-existing run branch is reusable only when its GitHub ref
resolves to the same immutable verified result SHA. This reconciles a crash
after a successful push and before Draft PR creation; another head is a
collision and is never updated.

The route is limited to controlled fixtures until a separately authorized
disposable owner target has been approved and exercised. The local fixture
contract does not establish live GitHub support.

Altruforge's owned preflight and contribution clones persist
`core.autocrlf=false` and `core.eol=lf` in their own local Git configuration
before initial checkout. Later checkouts use the same settings. Host defaults
must not rewrite pinned instruction bytes and change the policy digest between
the contributor and the trusted coordinator. Project `.gitattributes` remain
in effect; the user's global/system Git configuration is not changed.

## Logout and scope

Removing a local project selection or workspace does not affect the contributor's global GitHub CLI session or upstream repository. To disconnect, the contributor uses the GitHub CLI's own logout command. Organization-wide changes, custom browser-session extraction, and private repositories are unsupported.

## Evidence

Deterministic adapter and local-Git fixture tests cover account verification without token output, public/private target handling, opt-in, pinned base, safe Unicode/spaced paths, branch/fork remotes, and rejection of existing workspace paths. Live account verification and GitHub Actions results are recorded in the MVP-05 task handoff; tests do not create a fork in an unsuspecting repository.
