# Linux desktop

The desktop uses the shared Elm workspace, sign-in, drawers, browser passkeys and loopback API. A Zig launcher opens the system Chrome or Chromium in app mode, using a private browser profile. The desktop does not embed a browser or provide a privileged bridge. Only use the synthetic lab. Platform authenticator support depends on the browser and operating system.

Install the [sandbox requirements](../../local/connected.md), Zig (tested with 0.17.1) and a graphical Chrome or Chromium installation. From the repository root run

    ./latinum --desktop

This starts the persistent sandbox and opens the first window on localhost port 8791. Keep it running. In other terminals open a separate profile for each additional participant.

    ./latinum --window operations
    ./latinum --window reviewer
    ./latinum --window second-reviewer

Use an individual profile for each person. The profile name never grants a role. The initial profile is default. Set LATINUM_WINDOW_NAME before launching to change it. If the browser service is already running, including a disposable provider lab, use only the window command. Never enter an invitation in a window unless you started the local service.

The profile root is $XDG_DATA_HOME/latinum or ~/.local/share/latinum. Browser profiles can persist across restarts. Closing the first desktop process stops the sandbox it started. Closing a secondary window does not stop it. Shared profiles on an already running browser may reuse that browser process. Sign out explicitly before handing over the workstation.

The separate [Gooey experiment](../workstation/README.md) and paired terminal remain read-only. Desktop comparison uses disposable Chromium profiles, an isolated Playwright transport and virtual authenticators. Hardware passkeys, desktop OIDC integration with external providers, signed installers, macOS and Windows remain unqualified.

## Reproduce the launcher

Linux x86-64 uses Zig's baseline CPU target. The other architectures retain
their native target. With the workflow's verified Zig 0.17.1 distribution,
run this from the repository root in a fresh output directory.

    ZIG=/path/to/zig bash apps/desktop/check-build.sh "$(mktemp -d)/window"

The browser and both installed package jobs check the same SHA-256 before
launch. When the launcher or toolchain changes, compare two builds from
separate clean directories and review the new digest in check-build.sh.
The pin covers only the executable, excluding the system browser and profile.
