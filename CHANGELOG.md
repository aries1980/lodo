# Changelog

All notable changes to Lodo, generated from the commit history by
[git-cliff](https://git-cliff.org).

## 0.4.1 - 2026-12-21

### Features

- Add safe fixes to issues screen #72 ([84a4f4a](https://github.com/aries1980/lodo/commit/84a4f4a213a2026d8b877ddcff55d2289784f4c7))
- Add read-only issues screen #71 ([4d7a49f](https://github.com/aries1980/lodo/commit/4d7a49f8fdbd16c8ced5c078d411733b6a985faa))
- Confirm actions, viewport overlays, and split model ([9193632](https://github.com/aries1980/lodo/commit/9193632d317bd7ce72689a87f561e9caf30f2f69))
- Complete and delete tasks with styled footer #53 ([d0677dc](https://github.com/aries1980/lodo/commit/d0677dc5ba5f35f71b4f553e37a28c74dd5847cb))
- Add help overlay, view header, status lifecycle, width-aware hints #53 ([fb284a7](https://github.com/aries1980/lodo/commit/fb284a7f3f5d7a839616791e3caa8b5e33934b15))
- Add new-task editor guidance and configurable template #52 ([a630234](https://github.com/aries1980/lodo/commit/a63023486363825a1222b1fe8e925275aad1912a))
- Refine new-task validation with title, duplicate confirm, destination change, partial failure #51 ([82f01c7](https://github.com/aries1980/lodo/commit/82f01c77a5f71650ff2d8fcb160d78786140235a))
- Remember new-task destination and show breadcrumb and success feedback #49 ([c966bf2](https://github.com/aries1980/lodo/commit/c966bf25823d6806fd9f0a1e28cc8291887675f9))
- Merge page creation into filterable create-or-select picker #50 ([1f516b9](https://github.com/aries1980/lodo/commit/1f516b960c93d1ffa670f52d7eb17f0109715951))
- Add manual reload and stale-write guard #46 ([a0939b1](https://github.com/aries1980/lodo/commit/a0939b1d0cbed80c9c7c010440b710f768698dd9))
- Add responsive task table with Page column and empty state #45 ([5c1315d](https://github.com/aries1980/lodo/commit/5c1315d73d8e64d37409a8d08341fd1e66ea789b))
- Add list filter and sort modes #44 ([0d6d84e](https://github.com/aries1980/lodo/commit/0d6d84e3e1cdfd0315b49f52967018061cf5124d))
- Split failure states, add save retry and progress feedback #48 ([7087a8d](https://github.com/aries1980/lodo/commit/7087a8df5dccc10dad469c43ac4d3207a03a5fb7))
- Add shared filterable picker with paging #43 ([43f748b](https://github.com/aries1980/lodo/commit/43f748b35416146720a44404b3beb39a2adaf288))
- Add task creation flow and migrate to Charm v2 #39 ([fae4506](https://github.com/aries1980/lodo/commit/fae4506a736c2c6bf2da61857fef0acd60e4b9d5))
- Add native SQLite task lists backend #34 ([e60c4fb](https://github.com/aries1980/lodo/commit/e60c4fbf9f87ec48113eb6023c2a694c1186b7cd))

### Bug fixes

- Align validation with backend parsing and native metadata #70 ([538409a](https://github.com/aries1980/lodo/commit/538409ab678f3e66a7cef6ee9288ff42d4641dc0))
- Budget height and add expanded properties view #69 ([6e8f692](https://github.com/aries1980/lodo/commit/6e8f692986a8984a24da0a37bc3842d83ed10263))
- Keep filter state and add literal picker input #68 ([fe1d23c](https://github.com/aries1980/lodo/commit/fe1d23cfefc46344f70db65c22c4230fde1ec5fc))
- Quiet visual hierarchy and responsive header/footer #67 ([098148d](https://github.com/aries1980/lodo/commit/098148deb60982f1f711b10f06d3a670acf04823))
- Harden Google OAuth scopes and state checks #66 ([07d06a3](https://github.com/aries1980/lodo/commit/07d06a3efe9834c1fca1e1ec7d3ff381d8380285))
- Hide and redact secrets in prompts and errors #65 ([065ecb8](https://github.com/aries1980/lodo/commit/065ecb8425382a680c9d46e09fa16e3820bb4d07))
- Escape control characters in human output #64 ([f1c1cb0](https://github.com/aries1980/lodo/commit/f1c1cb0db9886cd15ba46d99a3afd6285fdd17cc))
- Require verified TLS with trusted CAs #63 ([40be072](https://github.com/aries1980/lodo/commit/40be072b632d2adc7d62dfc2f9ba1b7a4e56e461))
- Bind auth and sync to trusted origins #62 ([7cdd8da](https://github.com/aries1980/lodo/commit/7cdd8daad47694152dabb1b21b794f29da39a905))
- Show delete scope and recheck affected subtree #61 ([5056f4c](https://github.com/aries1980/lodo/commit/5056f4c2ce3af4db4e1714b3a3d43784fb579dfd))
- Complete latest reviewed content and warn on hidden descendants #60 ([8a7533b](https://github.com/aries1980/lodo/commit/8a7533bb171f5cbe94b6cf305a0627a67ab4dd03))
- Strengthen conflict guard and conditional writes #59 ([c319fd9](https://github.com/aries1980/lodo/commit/c319fd9f2d2440bc69488f7e47d62495ba4156bc))
- Refresh sources and stage mutations until acknowledged #58 ([081c392](https://github.com/aries1980/lodo/commit/081c39203c08b04db702f2a758af5670516fdd41))
- Recover partial and uncertain saves without duplicates #57 ([c2e5e24](https://github.com/aries1980/lodo/commit/c2e5e24c3b2086bb4bdeac6bb53c3d26bd38fcd6))
- Keep saved identity when filter hides added task #56 ([17cbf5b](https://github.com/aries1980/lodo/commit/17cbf5b39bd8445c87d81a20788bcdaaaabc5991))
- Make destination cancel side-effect free #55 ([7c1122f](https://github.com/aries1980/lodo/commit/7c1122f4bafb56db0f7b6596a823979c287e6870))
- Preserve view origin and resolve TUI defects ([8524b17](https://github.com/aries1980/lodo/commit/8524b171671e7386e126343309b3e7dc2eade8a3))
- Treat unchanged editor sessions as no-op and preserve drafts #47 ([1ecf725](https://github.com/aries1980/lodo/commit/1ecf725f12b83e84ca0f171d4915df4698fe94c4))
- Handle paste and trimming in new page input #39 ([b58bbce](https://github.com/aries1980/lodo/commit/b58bbced1e0ece563d0e0743ee66b2c632ddbb03))
- Gate task creation on backend write capabilities #39 ([cc87a22](https://github.com/aries1980/lodo/commit/cc87a2210a8f46b78053f6bbea40d8cdf42dbf77))
- Keep page picker within terminal height #39 ([fafb949](https://github.com/aries1980/lodo/commit/fafb9497b2fe677dbba84d1f84080256ab2dd5d2))
- Sync DB status when appending task blocks #39 ([768d5e2](https://github.com/aries1980/lodo/commit/768d5e286a5605c69f21fcd20511d731de62ad30))
- Validate new tasks against canonical time maps #39 ([a7e7614](https://github.com/aries1980/lodo/commit/a7e7614bc202a493314b0334ae8f5f8d607e9aaa))

### Documentation

- Update README and CONTEXT for TUI and backends ([1e00276](https://github.com/aries1980/lodo/commit/1e00276ff48a2e557d7011747e6021563bc8b625))

### Maintenance

- Upgrade YAML library to v4 #54 ([47b1474](https://github.com/aries1980/lodo/commit/47b1474436d50b5e11afacefae7a3fce5c134cab))
- Bump github.com/charmbracelet/bubbletea (#37) ([bcc2d9b](https://github.com/aries1980/lodo/commit/bcc2d9b3b504cd1291e19f0b4cf4821b4cdda49f))
- Bump modernc.org/sqlite from 1.63.0 to 1.64.0 (#38) ([4671dfd](https://github.com/aries1980/lodo/commit/4671dfd4104f06a27df803fb4088c3bf5cf7dd31))
- Bump github.com/charmbracelet/bubbles from 1.0.0 to 1.0.1 (#36) ([09b4bd2](https://github.com/aries1980/lodo/commit/09b4bd234e224dd6c3bb7ac20b9e74f5cafb0223))
- Bump github.com/charmbracelet/lipgloss from 1.1.0 to 1.1.1 (#35) ([1a3e325](https://github.com/aries1980/lodo/commit/1a3e32541dab140a61c398cb8a29de9cf8c18e4c))

[Full changelog](https://github.com/aries1980/lodo/compare/0.3.0...0.4.1)

## 0.3.0 - 2026-12-01

### Features

- Support DB graph flavour #32 ([f8c0202](https://github.com/aries1980/lodo/commit/f8c0202439e5eecce02e5830e0672af8421db997))
- Add personal mobile sync transport #29 ([d1ed834](https://github.com/aries1980/lodo/commit/d1ed834e09ccd1ed16dad3b349352667cdf4dc44))
- Google Keep backends behind a graph seam #29 ([7e5a9ac](https://github.com/aries1980/lodo/commit/7e5a9acdac744b9cc0f9bddebadca1ab2fb38d73))
- Fan out graph, calendar, and calendar-write I/O ([c6bad4a](https://github.com/aries1980/lodo/commit/c6bad4a114cee5c9be9257c588470d4e47cfd65a))
- Pin the scheduling clock with a hidden --now/LODO_NOW ([fb8710f](https://github.com/aries1980/lodo/commit/fb8710f795c01f61f41faa90f30b6e43e4a1d063))
- Centralize and version the --json result schema ([e24383a](https://github.com/aries1980/lodo/commit/e24383aca2c3f496bbe63fbbb771657da34e99f1))
- Selectable ui.theme schemes with theme files, concrete default ([74c0039](https://github.com/aries1980/lodo/commit/74c00394e5a970194f2f57e7dbb301df48b3ed94))
- Bare lodo opens a validated $EDITOR task TUI ([5c01f78](https://github.com/aries1980/lodo/commit/5c01f78e093c4e11d819fd3ab3f7254282f0090d))

### Bug fixes

- Guard graph writes and TUI save validation #32 ([d50a05d](https://github.com/aries1980/lodo/commit/d50a05d33cdc394874e6bd4240d24a3915642616))
- Assert hollow behavior steps, tighten calendar 404 mapping and bound parser recursion #32 ([de42cc9](https://github.com/aries1980/lodo/commit/de42cc9b3425acf474e5870529ffcaebbf8a419a))
- Accept a pasted keep cookie line #29 ([12df39b](https://github.com/aries1980/lodo/commit/12df39bca7b366f7d6438e6b8beb04a1c99d101e))
- Negotiate HTTP/2 with Google auth #29 ([80b5aa5](https://github.com/aries1980/lodo/commit/80b5aa546b3e8ae861ec9914507719a7104a4a1f))
- Bind calendar state, gate Keep reads, and preserve active blocks #30 ([9d028d2](https://github.com/aries1980/lodo/commit/9d028d2a160738ffd79384c419464f000a017a0d))
- Emit explain dispositions in the shared wire shape ([7fc922e](https://github.com/aries1980/lodo/commit/7fc922e3c377fd954ed6db1b2d03690afc7b6994))
- Warn once for invalid ui.theme in check without calendar ([0e7b08c](https://github.com/aries1980/lodo/commit/0e7b08c7c7cf4b99bcd0116690e902c8b6d91475))

### Documentation

- Authoring guidance for lists, cards and labels #29 ([2d52d74](https://github.com/aries1980/lodo/commit/2d52d744d12cfdbdcd99af47b4c32e419ec778c7))
- Note the browserless auth path #29 ([31b6581](https://github.com/aries1980/lodo/commit/31b6581913149745c89e9c5ad4ca858ff5757928))
- Document personal auth and multiple accounts #29 ([64154da](https://github.com/aries1980/lodo/commit/64154da10f7318dce59cae0bb6e7b29ed651b345))
- Document the pinned scheduling clock ([b6db2d8](https://github.com/aries1980/lodo/commit/b6db2d8396ddd6ed34e6611caf58b3883ea8fbea))
- Document the JSON wire boundary (ADR 0023) ([f21de12](https://github.com/aries1980/lodo/commit/f21de127b60bfb1922e172b3241853013f5f0336))
- Record the TUI as a place intent is authored ([5802a98](https://github.com/aries1980/lodo/commit/5802a98aebb3963253b93d343c3aeaf19568ac68))

### Maintenance

- Bump golangci/golangci-lint-action from 8 to 9 (#26) ([7ef1d3d](https://github.com/aries1980/lodo/commit/7ef1d3dc2b884312ce6bcca0d377af5c460f7e61))
- Bump golang.org/x/oauth2 from 0.37.0 to 0.38.0 (#27) ([fee31a5](https://github.com/aries1980/lodo/commit/fee31a550fbf4cebd9526ea5d8a020ae5527c4b1))
- Bump modernc.org/sqlite from 1.61.1 to 1.63.0 (#31) ([5876ebe](https://github.com/aries1980/lodo/commit/5876ebe9a5af37bee9c061a846d1a2fb8ca0bff4))

[Full changelog](https://github.com/aries1980/lodo/compare/0.2.1...0.3.0)

## 0.2.1 - 2026-11-15

### Features

- Zip windows archives and publish deb rpm apk packages ([7d40279](https://github.com/aries1980/lodo/commit/7d40279ed3b4202a756feca174b9f1197d8ce5d7))

[Full changelog](https://github.com/aries1980/lodo/compare/0.2.0...0.2.1)

## 0.2.0 - 2026-11-15

### Features

- Move PO files to ./translations with lowercase names ([5227345](https://github.com/aries1980/lodo/commit/522734579df2c73e4d7b2d6da91612229c30b468))
- Add en-US base with en-GB PO + friendly date/time formats ([a340b4f](https://github.com/aries1980/lodo/commit/a340b4f4eea5c372a949c6cd9012fcef99aa6562))
- Advisory suggestions for infeasible tasks #3 ([067342f](https://github.com/aries1980/lodo/commit/067342fe23ad0bc6bd47e5b6e2dbe25db485fb8a))
- Fail early with exponential retry when Logseq is down ([c96df50](https://github.com/aries1980/lodo/commit/c96df502ea26a1667f1b0fcf58cc0bbc365896b1))
- Explain placement decisions #4 ([7a18b51](https://github.com/aries1980/lodo/commit/7a18b51cd9d8433caf8432ea298c928385b78e24))

### Bug fixes

- Use cosign-installer v3 in release workflow ([4d4f90f](https://github.com/aries1980/lodo/commit/4d4f90fb770a5fc4b47efdb1b1c009fdf3f5290d))
- Scan release tarball via sbom file input ([f9c49e7](https://github.com/aries1980/lodo/commit/f9c49e78f5c4bc1f13d77aaffcee25a4d45ae2c9))
- Expand VERSION in sbom and attest inputs via env context ([b097fce](https://github.com/aries1980/lodo/commit/b097fce1e9b0281f793c9f7025a68049ee301494))
- Scope lowercase check to PO files #25 ([c6d3d9f](https://github.com/aries1980/lodo/commit/c6d3d9fdbf8e5e9b8150eea68757b197d28f45a6))
- Translate help text via PO files #25 ([375bcda](https://github.com/aries1980/lodo/commit/375bcda2d05d3a2d96fa0d8986979d42a762bcbd))
- Use valid gomod and github-actions ecosystems in dependabot config ([f290baa](https://github.com/aries1980/lodo/commit/f290baa37334c8d008f369cde22507766477cb8e))
- Name calendar and hint re-auth on invalid_grant and 401 ([ce02b91](https://github.com/aries1980/lodo/commit/ce02b9121d1b11846a10587ceec28a30a4a83d3b))
- Harden calendar reconciliation and input edge cases ([f60b1f4](https://github.com/aries1980/lodo/commit/f60b1f4d12d8905d083642049f2eeb4e7aef6e59))

### Documentation

- Short translator guide with tool links ([448537b](https://github.com/aries1980/lodo/commit/448537b684470cfeac5bb9e0b53a32bb855f1e1e))
- Document partial-completion pattern in entering-tasks guide ([998f57a](https://github.com/aries1980/lodo/commit/998f57a3dd1d10392b9fc3be6a2524303c58002c))
- Tie-break glossary, explain coverage, probe and re-auth notes, CONTRIBUTING, docker runtime support ([8589a16](https://github.com/aries1980/lodo/commit/8589a16f0b0eea0f97ec110afb19aba051c81661))
- Improve codebase readability and agent navigation ([fcee9d3](https://github.com/aries1980/lodo/commit/fcee9d3431e66ae8fe372cc627c4e1eee6a02c87))

### Maintenance

- Validate PO files with msgfmt on Alpine ([0ee589b](https://github.com/aries1980/lodo/commit/0ee589b9aa88ba1f05c0a521cc7b6a7804000e2d))
- Bump actions/deploy-pages from 4 to 5 (#18) ([319f446](https://github.com/aries1980/lodo/commit/319f446ab8164aa75a2f5af942aa245a05de43ab))
- Bump actions/upload-pages-artifact from 3 to 5 (#19) ([1164481](https://github.com/aries1980/lodo/commit/1164481a675135f9cb72610f80f2bc5ea386c1c9))
- Bump actions/configure-pages from 5 to 6 (#20) ([a6a059c](https://github.com/aries1980/lodo/commit/a6a059c272b64abdb862ccb2ff18e6445f82cd10))
- Bump modernc.org/sqlite from 1.61.0 to 1.61.1 (#21) ([d4f3a35](https://github.com/aries1980/lodo/commit/d4f3a35bcd38a7dfd9d9c70d7dcf4aef30670a7e))
- Bump actions/checkout from 4 to 7 (#22) ([6b11be0](https://github.com/aries1980/lodo/commit/6b11be064ff8b5cc7fab572a89a57a32ba4bc1ce))
- Generate the changelog and release notes from the commit history ([e73f10c](https://github.com/aries1980/lodo/commit/e73f10c54b0796df1899875132c71594081d1f50))
- Pin the Go toolchain in go.mod ([4cae433](https://github.com/aries1980/lodo/commit/4cae4336a1222fddc09808b5e29b234d33b68359))
- Release workflow for signed multi-arch binaries on tags ([f852769](https://github.com/aries1980/lodo/commit/f852769c222a5a73c36668eadbbf835343330108))

[Full changelog](https://github.com/aries1980/lodo/compare/0.1.1...0.2.0)

## 0.1.1 - 2026-10-22

### Maintenance

- Upgrade to Go 1.27.3 and golangci-lint 2.15.0 ([81f1169](https://github.com/aries1980/lodo/commit/81f11691724f698fcf725bfcfd8e385d48af54a6))

[Full changelog](https://github.com/aries1980/lodo/compare/0.1.0...0.1.1)

## 0.1.0 - 2026-10-19

### Features

- JSONL logs for CI/cron plus colored human output with summaries ([5d9bde3](https://github.com/aries1980/lodo/commit/5d9bde3f0a1a0771b413e12b4af11d80f06d39cf))
- Read multiple graphs with per-graph default time maps ([585862c](https://github.com/aries1980/lodo/commit/585862c94648c9ff456fff6af48ef8050d50e1ed))
- Never spill into a better tier than the project map ([2eccd76](https://github.com/aries1980/lodo/commit/2eccd76e645cded04c0b47ce3aad68d15e4f8d42))
- Project Time Maps spill tier-first into default ([3f7489b](https://github.com/aries1980/lodo/commit/3f7489bbfc68cdc215c54ddebd17a38052d91edf))
- Offer to create a missing Time Maps page on confirmation, -y to pre-answer ([abb44b0](https://github.com/aries1980/lodo/commit/abb44b07675ce4afab469fd956c15ec4b6d9e3c5))
- Pass credentials via env vars and secret CLI flags ([6c96937](https://github.com/aries1980/lodo/commit/6c969379845fe47c05215a105233a846c798bef4))
- Fit Time Map preference tiers green-yellow-red ([e44ba5c](https://github.com/aries1980/lodo/commit/e44ba5c8ffee4653a8337b3ee9b7793d91059d41))
- Read shared calendars as busy-only sources ([b821798](https://github.com/aries1980/lodo/commit/b82179807f56f7a61dac9bff1906113bf0ca75a4))
- Support task dependencies and nesting across planner, store, report and specs ([d9fc1b5](https://github.com/aries1980/lodo/commit/d9fc1b5da8eefa5d5fcdca85725705b6bec6166d))
- Store bindings in SQLite, reconcile calendar edits, write the schedule ([83892b9](https://github.com/aries1980/lodo/commit/83892b9092b483dd39c7beecf90fe6d631861e91))
- Read Google Calendar events and project busy time into forecast ([debba8d](https://github.com/aries1980/lodo/commit/debba8df93e5f38278db8302ac6ff657a109484c))
- Run the loopback OAuth flow and store the Google refresh token ([086d90c](https://github.com/aries1980/lodo/commit/086d90c0376fd02208d301a0c0ed4133b58c31b8))
- Wire the read side so check and forecast run for real ([11a3afa](https://github.com/aries1980/lodo/commit/11a3afa81282b1f9f9a0184258144500d624f96d))
- Resolve Logseq payloads into Tasks, Time Maps and a report ([f0f4c6a](https://github.com/aries1980/lodo/commit/f0f4c6ad374fb861f71ecb64d9d6886a852be0fb))
- Read a Logseq graph over its HTTP API with one file-graph adapter ([6ad717c](https://github.com/aries1980/lodo/commit/6ad717c4d931dc7e3572a0fba7c231381155c7d2))
- Load config.yaml and the 0600 credentials cache ([edc0277](https://github.com/aries1980/lodo/commit/edc02779496fc1ad63ba9efcf3b964878bac95aa))
- Add the I/O-free scheduling core (model, parse, grid, planner) ([47f9f27](https://github.com/aries1980/lodo/commit/47f9f2730d80fe07d229a4a9cf8e39399d1e1a2e))

### Bug fixes

- Fall back to patch on calendar 409 duplicate-id inserts ([d75f335](https://github.com/aries1980/lodo/commit/d75f335710986a870a5d36f6cce022a146a0b0bb))
- Fold Logseq camelCase keys back to kebab-case ([b80d228](https://github.com/aries1980/lodo/commit/b80d2287f3f2d594d2acc511f7e8076cb25123c3))
- Hint at logseq.insecure on TLS trust failure ([74ead07](https://github.com/aries1980/lodo/commit/74ead07fd4e73d4dbde682a97f07af5f1f9b124a))
- Trust the CI workspace in git so Hugo's GitInfo data builds ([101f38b](https://github.com/aries1980/lodo/commit/101f38b22b13da6aeb2032899c8a0b8048db78fb))

### Documentation

- Note the prompted Time Maps bootstrap across specs and guides ([6224f8a](https://github.com/aries1980/lodo/commit/6224f8a9206e9eddc97a3261776a00521e048bbd))
- Render secret-flags note as geekdoc warning hint ([cde0e0c](https://github.com/aries1980/lodo/commit/cde0e0cf12ea7b25873b28a298613200747045ca))
- Show multiple read_calendars in config example ([1a27c78](https://github.com/aries1980/lodo/commit/1a27c788926fc0153e718ffb4cdd5c6650fe7e17))
- Expand entering-tasks guide with front matter and nesting examples ([262a3b3](https://github.com/aries1980/lodo/commit/262a3b348b563c519a0592e2067756626b6acb80))
- Add shared-calendar busy-time and reconciliation diagrams ([63f6b01](https://github.com/aries1980/lodo/commit/63f6b01e24c2dcb4d076cff0baee823bd80c657b))
- Add scheduling eligibility, placement and infeasibility flowcharts ([b159016](https://github.com/aries1980/lodo/commit/b159016ef29c5f782500fc132c8c067a135d3a5c))
- Adding how to create your personal Google Calendar app ([b0877fd](https://github.com/aries1980/lodo/commit/b0877fd977fa92b35d7ff3afca2d807ab14ee248))
- Record Google Tasks API as out of scope ([335531c](https://github.com/aries1980/lodo/commit/335531c230c8dc65dd3c0de1cae5994a80b8e567))
- Keep a Pinned Block's span, not just its time ([7da16ca](https://github.com/aries1980/lodo/commit/7da16ca8c886be623515f4db9e9e36c165207484))
- Fix edit-on-github links for the docs site root ([73d5089](https://github.com/aries1980/lodo/commit/73d5089a6c7a05d753d8a8aea35c14c3dc64f69a))
- Make docs/ the self-contained Hugo site root ([756a127](https://github.com/aries1980/lodo/commit/756a127c06261a156c4b7b70e2a77fd62dc6b37e))
- Add ADR 0010 and clarify scheduling details ([1a01f1a](https://github.com/aries1980/lodo/commit/1a01f1a8a8d31db40b36883f2dd2fa3ce2ec54db))
- Add front matter and site preview instructions ([3b8031b](https://github.com/aries1980/lodo/commit/3b8031bbfb52d88430812e977e01f5bd197e14a0))
- Add v0.1 specification and ADRs ([f6ba8ee](https://github.com/aries1980/lodo/commit/f6ba8ee30858e0e3f5fd390aacee93ec347df840))


