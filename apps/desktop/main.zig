// Linux desktop host. Use the system Chromium app window for platform WebAuthn.
// No native bridge, remote debugging, arbitrary URL or forwarded browser flags.
extern "c" fn getenv([*:0]const u8) ?[*:0]const u8;
extern "c" fn snprintf([*]u8, usize, [*:0]const u8, ...) c_int;
extern "c" fn execlp([*:0]const u8, [*:0]const u8, ...) c_int;

pub fn main() !void {
    const profile = getenv("LATINUM_DESKTOP_PROFILE") orelse return error.PrivateProfileRequired;
    if (profile[0] != '/') return error.PrivateProfileRequired;
    var directory: [4096]u8 = undefined;
    const n = snprintf(&directory, directory.len, "--user-data-dir=%s", profile);
    if (n <= 0 or n >= directory.len) return error.InvalidPath;
    const browsers = [_][*:0]const u8{ "google-chrome", "chromium", "chromium-browser" };
    for (browsers) |browser| {
        _ = execlp(browser, browser, &directory, "--no-first-run", "--no-default-browser-check", "--disable-extensions", "--class=Latinum", "--app=http://localhost:8791/", @as(?*anyopaque, null));
    }
    return error.ChromeOrChromiumRequired;
}
