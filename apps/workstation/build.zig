const std = @import("std");
pub fn build(b: *std.Build) void {
    const target = b.standardTargetOptions(.{});
    const optimize = b.standardOptimizeOption(.{});
    const deps = if (target.result.os.tag == .linux) b.dependency("gooey", .{ .target = target, .optimize = optimize, .@"linux-backend" = @as([]const u8, "wayland_cpu") }) else b.dependency("gooey", .{ .target = target, .optimize = optimize });
    const module = b.createModule(.{
        .target = target,
        .optimize = optimize,
        .root_source_file = b.path("src/main.zig"),
        .imports = &.{ .{ .name = "gooey", .module = deps.module("gooey") }, .{ .name = "components", .module = deps.module("gooey-components") } },
    });
    const app = b.addExecutable(.{ .name = "latinum-workstation", .root_module = module });
    b.installArtifact(app);
    const tests = b.addRunArtifact(b.addTest(.{ .root_module = module }));
    b.step("test", "Exercise the offline workstation").dependOn(&tests.step);
}
