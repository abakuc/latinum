// Offline design study. All records are fixtures, and no command can post.
const std = @import("std");
const gooey = @import("gooey");
const Button = @import("components").Button;
const ui = gooey.ui;
const Cx = gooey.Cx;
const hex = ui.Color.hex;
const bg = 0x0e131a;
const panel = 0x151c25;
const edge = 0x2a3543;
const white = 0xedf2f9;
const muted = 0xa1afbf;
const mint = 0x55dfc2;
const amber = 0xffc679;
const blue = 0x90b6ff;
const Status = enum { unknown, reserved, settled, review, voided };
const Entry = struct {
    id: []const u8,
    time: []const u8,
    party: []const u8,
    minor: u128,
    status: Status,
    incoming: bool = false,
};
const entries = [_]Entry{
    .{ .id = "TX-1842", .time = "15:58:03", .party = "Harbour Works", .minor = 6000, .status = .unknown },
    .{ .id = "TX-1841", .time = "15:54:12", .party = "Northfield Studio", .minor = 2400, .status = .review },
    .{ .id = "TX-1840", .time = "15:51:40", .party = "Holloway & Co", .minor = 560000, .status = .settled, .incoming = true },
    .{ .id = "TX-1839", .time = "15:39:05", .party = "Beacon Supply", .minor = 1150, .status = .reserved },
    .{ .id = "TX-1838", .time = "15:31:22", .party = "Meridian Works", .minor = 92800, .status = .settled, .incoming = true },
    .{ .id = "TX-1837", .time = "15:22:47", .party = "Atlas Freight", .minor = 3800, .status = .voided },
    .{ .id = "TX-1836", .time = "15:18:11", .party = "Portland Partners", .minor = 123400, .status = .settled, .incoming = true },
};
const Next = struct {};
const Previous = struct {};
const Filter = struct {};
pub const State = struct {
    selected: usize = 0,
    exceptions: bool = false,
    recovered: bool = false,
    fn status(s: *const State, i: usize) Status {
        return if (i == 0 and s.recovered) .reserved else entries[i].status;
    }
    fn visible(s: *const State, i: usize) bool {
        return !s.exceptions or switch (s.status(i)) {
            .unknown, .review, .reserved => true,
            else => false,
        };
    }
    pub fn select(s: *State, i: usize) void {
        if (i < entries.len and s.visible(i)) s.selected = i;
    }
    fn step(s: *State, delta: usize) void {
        var i = s.selected;
        for (0..entries.len) |_| {
            i = (i + delta) % entries.len;
            if (s.visible(i)) {
                s.select(i);
                return;
            }
        }
    }
    pub fn next(s: *State) void {
        s.step(1);
    }
    pub fn previous(s: *State) void {
        s.step(entries.len - 1);
    }
    pub fn filter(s: *State) void {
        s.exceptions = !s.exceptions;
        if (!s.visible(s.selected)) s.selected = 0;
    }
    pub fn lookup(s: *State) void {
        // The offline response is a single read by stable ID. No retry or settlement.
        if (s.selected == 0) s.recovered = true;
    }
    pub fn reset(s: *State) void {
        s.* = .{};
    }
};
pub const App = gooey.App(State, render, .{
    .title = "Latinum  /  Offline sandbox",
    .width = 1280,
    .height = 800,
    .min_width = 1180,
    .min_height = 720,
    .limits = blk: {
        var limits = gooey.ResourceLimits.standard;
        limits.text.fonts.mono_variants = &.{.regular};
        break :blk limits;
    },
    .fonts = .{ .mono = .{ .system = .monospace } },
    .theme = &gooey.Theme.dark,
    .keymap = gooey.keymaps.text_default ++ &[_]gooey.keymaps.Binding{
        .{ .keys = "j", .action = ui.action(Next) }, .{ .keys = "k", .action = ui.action(Previous) }, .{ .keys = "f", .action = ui.action(Filter) },
    },
});
pub const main = App.main;

fn text(label: []const u8, size: u16, color: u32) ui.Text.Element {
    return ui.text(label, .{ .size = size, .weight = if (size >= 17) .semibold else .regular, .color = .{ .rgba = hex(color) } });
}
fn mono(label: []const u8, size: u16, color: u32) ui.Text.Element {
    return ui.text(label, .{ .size = size, .family = .mono, .color = .{ .rgba = hex(color) } });
}
const gap = ui.box(.{ .style = .{ .width = .fill } }, .{});
const rule = ui.box(.{ .style = .{ .width = .fill, .height = .{ .fixed = 1 }, .background = .{ .rgba = hex(edge) } } }, .{});
const row: ui.Style = .{ .width = .fill, .alignment = .center_cross, .gap = 12 };
fn graph(_: *const State, p: *ui.Painter) void {
    const b = p.bounds;
    const values = [_]f32{ 13, 18, 12, 15, 23, 15, 26, 20, 17, 33, 22, 32, 40, 31, 35, 29, 25, 41, 32, 44, 38, 58, 43, 53, 41, 37, 31, 40, 33, 51, 43, 46, 64, 58, 75, 59, 69, 55, 47, 62, 56, 70, 65, 83, 74, 86, 81, 92 };
    const step = (b.width - 12) / @as(f32, values.len - 1);
    for (0..4) |i| {
        const y = b.y + b.height * @as(f32, @floatFromInt(i)) / 3;
        p.line(.{ b.x, y }, .{ b.x + b.width, y }, 1, hex(edge));
    }
    for (values, 0..) |v, i| {
        const x = b.x + 6 + step * @as(f32, @floatFromInt(i));
        const y = b.y + b.height * (1 - v / 100);
        p.line(.{ x, y }, .{ x, b.y + b.height }, step * 0.52, hex(0x1a4143));
        if (i > 0) p.line(.{ x - step, b.y + b.height * (1 - values[i - 1] / 100) }, .{ x, y }, 2, hex(mint));
        if (i == values.len - 1) {
            p.circle(.{ x, y }, 6, hex(0x245756));
            p.circle(.{ x, y }, 3, hex(mint));
        }
    }
}
fn logo(_: *const State, p: *ui.Painter) void {
    const b = p.bounds;
    for (0..3) |i| {
        const x = b.x + @as(f32, @floatFromInt(i)) * 8;
        p.line(.{ x, b.y + 22 }, .{ x + 8, b.y + 2 }, 5, hex(if (i == 0) 0x327a75 else if (i == 1) 0x42b29e else mint));
    }
}
fn money(buf: *[64]u8, n: u128) []const u8 {
    return std.fmt.bufPrint(buf, "£{d}.{d:0>2}", .{ n / 100, n % 100 }) catch unreachable;
}
fn statusName(status: Status) []const u8 {
    return switch (status) {
        .unknown => "Unknown",
        .reserved => "Reserved",
        .review => "In review",
        .settled => "Settled",
        .voided => "Voided",
    };
}
fn tint(status: Status) u32 {
    return switch (status) {
        .unknown => amber,
        .reserved => blue,
        .review => 0xc4adff,
        .settled => mint,
        .voided => muted,
    };
}
const Line = struct {
    i: usize,
    pub fn render(l: Line, cx: *Cx) void {
        const s = cx.state(State);
        if (!s.visible(l.i)) return;
        const x = entries[l.i];
        const active = s.selected == l.i;
        const status = s.status(l.i);
        var buf: [64]u8 = undefined;
        const value = cx.fmt("{s}{s}", .{ if (x.incoming) "+" else "-", money(&buf, x.minor) });
        cx.render(ui.box(.{ .key = .{ .name = x.id }, .on_click = cx.on(State.select, .{ .arg = l.i }), .style = .{
            .direction = .row,
            .width = .fill,
            .height = .{ .fixed = 35 },
            .gap = 16,
            .alignment = .center_cross,
            .padding = .symmetric(12, 0),
            .background = .{ .rgba = hex(if (active) 0x1a3439 else panel) },
            .corner_radius = .all(5),
        } }, .{
            mono(x.time, 12, muted),                          mono(x.id, 13, if (active) mint else white),
            text(x.party, 14, white),                         gap,
            mono(value, 14, if (x.incoming) mint else white), ui.box(.{ .style = .{ .width = .{ .fixed = 85 } } }, .{text(statusName(status), 13, tint(status))}),
        }));
    }
};
const Pair = struct {
    label: []const u8,
    value: []const u8,
    pub fn render(self: Pair, cx: *Cx) void {
        cx.render(ui.row(row, .{ text(self.label, 13, muted), gap, mono(self.value, 13, white) }));
    }
};
const Inspector = struct {
    pub fn render(_: Inspector, cx: *Cx) void {
        const s = cx.state(State);
        const x = entries[s.selected];
        const status = s.status(s.selected);
        var buf: [64]u8 = undefined;
        const value = cx.fmt("{s}", .{money(&buf, x.minor)});
        cx.render(ui.box(.{ .a11y = .{ .role = .status, .label = statusName(status) }, .style = .{ .width = .{ .fixed = 326 }, .height = .fill, .padding = .all(18), .gap = 10, .background = .{ .rgba = hex(panel) } } }, .{
            ui.row(row, .{ mono("TRANSFER DETAILS", 12, muted), gap, mono(x.id, 13, mint) }),                                                  rule,
            text(x.party, 20, white),                                                                                                          mono(value, 30, white),
            ui.row(row, .{ text(statusName(status), 15, tint(status)), gap, text(if (x.incoming) "Incoming" else "Outgoing", 13, muted) }),    rule,
            Pair{ .label = "Ledger", .value = "Escrow / GBP" },                                                                                Pair{ .label = "Account", .value = "GB-0042" },
            Pair{ .label = "Time UTC", .value = x.time },                                                                                      rule,
            mono("ACTIVITY", 12, muted),                                                                                                       text(if (s.selected == 0) "01   Reservation requested" else "01   Instruction recorded", 14, white),
            text(if (s.selected == 0) "02   Connection interrupted" else "02   Snapshot received", 14, if (s.selected == 0) amber else muted),
            text(switch (status) {
                .unknown => "03   Awaiting status lookup",
                .reserved => "03   Funds reserved",
                .settled => "03   Posted to ledger",
                .review => "03   Waiting for review",
                .voided => "03   Reservation voided",
            }, 14, tint(status)),
            rule,
            ui.text(switch (status) {
                .unknown => "The reply was lost. Look up this transfer by ID before taking any further action.",
                .reserved => "The hold is confirmed. Settlement is a separate step and has not occurred.",
                .review => "A different authorised reviewer must approve this instruction.",
                .settled => "Posting is confirmed in the sample data. Reconciliation is still separate.",
                .voided => "The hold was released without settlement.",
            }, .{ .size = 14, .wrap = .words, .color = .{ .rgba = hex(muted) } }),
            ui.when(status == .unknown, lookupButton),
        }));
    }
};
fn lookupButton(cx: *Cx) void {
    cx.render(Button{ .label = "Look up transfer", .on_click = cx.on(State.lookup, .{}) });
}
pub fn render(cx: *Cx) void {
    const s = cx.state(State);
    cx.render(ui.box(.{ .actions = &.{
        .{ .action = ui.action(Next), .handler = cx.on(State.next, .{}) }, .{ .action = ui.action(Previous), .handler = cx.on(State.previous, .{}) }, .{ .action = ui.action(Filter), .handler = cx.on(State.filter, .{}) },
    }, .style = .{ .width = .fill, .height = .fill, .background = .{ .rgba = hex(bg) } } }, .{
        ui.row(.{ .width = .fill, .height = .{ .fixed = 56 }, .padding = .symmetric(24, 0), .gap = 19, .alignment = .center_cross, .background = .{ .rgba = hex(panel) } }, .{
            ui.paint(State, s, logo, .{ .width = .{ .fixed = 26 }, .height = .{ .fixed = 24 } }), text("L A T I N U M", 17, white),
            mono(" / ", 14, muted),                                                               text("North Treasury", 14, white),
            mono("SANDBOX", 12, amber),                                                           gap,
            mono("OFFLINE   /   SYNTHETIC DATA", 12, muted),                                      Button{ .label = "Reset scenario", .variant = .outline, .size = .small, .on_click = cx.on(State.reset, .{}) },
        }),
        rule,
        ui.row(.{ .width = .fill, .height = .fill }, .{
            ui.box(.{ .style = .{ .width = .fill, .height = .fill, .padding = .all(18), .gap = 10 } }, .{
                ui.row(row, .{ text("Ledger overview", 23, white), gap, mono("Escrow   /   GBP    GB-0042", 13, muted) }),
                ui.row(.{ .width = .fill, .gap = 28, .padding = .all(14), .alignment = .center_cross, .background = .{ .rgba = hex(panel) }, .corner_radius = .all(8) }, .{
                    ui.box(.{ .style = .{ .gap = 10 } }, .{ text("Last known available balance", 13, muted), mono("£182,450.00", 30, white), text("Snapshot at 15:57 UTC", 13, muted) }),
                    ui.box(.{ .style = .{ .width = .fill, .gap = 7 } }, .{
                        ui.row(row, .{ text("Transfer volume", 13, white), gap, mono("GBP   /   10 min", 11, mint) }),
                        ui.paint(State, s, graph, .{ .width = .fill, .height = .{ .fixed = 54 } }),
                        ui.row(row, .{ mono("08:00", 11, muted), gap, mono("12:00", 11, muted), gap, mono("16:00", 11, muted) }),
                    }),
                }),
                ui.row(row, .{ text("Recent transfers", 18, white), gap, Button{ .label = if (s.exceptions) "Show all" else "Open only", .size = .small, .variant = .secondary, .on_click = cx.on(State.filter, .{}) } }),
                ui.box(.{ .style = .{ .width = .fill, .gap = 2, .background = .{ .rgba = hex(panel) }, .padding = .all(6), .corner_radius = .all(8) } }, .{
                    ui.row(.{ .width = .fill, .padding = .symmetric(12, 9), .gap = 16 }, .{ mono("TIME UTC", 12, muted), mono("REF ID ", 12, muted), mono("COUNTERPARTY", 12, muted), gap, mono("AMOUNT GBP", 12, muted), ui.box(.{ .style = .{ .width = .{ .fixed = 85 } } }, .{mono("STATUS", 12, muted)}) }),
                    rule,
                    Line{ .i = 0 },
                    Line{ .i = 1 },
                    Line{ .i = 2 },
                    Line{ .i = 3 },
                    Line{ .i = 4 },
                    Line{ .i = 5 },
                    Line{ .i = 6 },
                }),
            }),
            Inspector{},
        }),
        rule,
        ui.row(.{ .width = .fill, .height = .{ .fixed = 36 }, .padding = .symmetric(24, 0), .alignment = .center_cross, .gap = 18 }, .{
            mono("J / K   Navigate", 12, muted), mono("F   Filter", 12, muted), mono("Tab   Focus controls", 12, muted), gap, mono("Reconciliation unchecked", 12, amber), mono("API disconnected", 12, muted),
        }),
    }));
}

test "lookup cannot resend an instruction or imply settlement" {
    var s = State{};
    try std.testing.expectEqual(Status.unknown, s.status(0));
    s.lookup();
    s.lookup();
    try std.testing.expectEqual(Status.reserved, s.status(0));
    s.next();
    s.lookup();
    try std.testing.expectEqual(Status.review, s.status(1));
    s.next();
    s.filter();
    try std.testing.expectEqual(@as(usize, 0), s.selected);
    try std.testing.expectEqual(Status.reserved, s.status(s.selected));
}

test "exact unsigned minor units" {
    var buf: [64]u8 = undefined;
    try std.testing.expectEqualStrings("£0.01", money(&buf, 1));
    try std.testing.expectEqualStrings("£3402823669209384634633746074317682114.55", money(&buf, std.math.maxInt(u128)));
}

test "keyboard navigation and filter change the displayed inspector" {
    for ([_]u64{ 42, 43 }) |seed| {
        try gooey.testing.simulate(App, seed, &.{
            .{ .expect = .{ .role = .status, .name = "Unknown" } },
            .{ .key = .j },
            .{ .expect = .{ .role = .status, .name = "In review" } },
            .{ .key = .j },
            .{ .expect = .{ .role = .status, .name = "Settled" } },
            .{ .key = .f },
            .{ .expect = .{ .role = .status, .name = "Unknown" } },
            .{ .key = .k },
            .{ .expect = .{ .role = .status, .name = "Reserved" } },
        });
    }
}

test "recover lost reply using only the keyboard" {
    try gooey.testing.simulate(App, 42, &.{
        .{ .expect = .{ .role = .status, .name = "Unknown" } },
        .{ .key = .tab },
        .{ .key = .tab },
        .{ .key = .tab },
        .{ .key = .@"return" },
        .{ .expect = .{ .role = .status, .name = "Reserved" } },
    });
}

test "negative control rejects a claim of settlement after lookup" {
    try std.testing.expectError(error.NameMismatch, gooey.testing.simulate(App, 43, &.{
        .{ .key = .tab },       .{ .key = .tab },                                       .{ .key = .tab },
        .{ .key = .@"return" }, .{ .expect = .{ .role = .status, .name = "Settled" } },
    }));
}
