# Latinum workstation

The [connected sandbox](../../local/connected.md) can launch this application with a reconciled read-only snapshot using a one-use browser pairing code. J and K navigate settlements. To avoid truncation, the viewer rejects snapshots over 64 rows. The standalone mode below remains independent of the API.

Optional native Gooey design prototype. No network, identity service, private dependency or ledger required. The seven transfers and activity series are synthetic. Reset scenario restores the original fixtures.

![Native workstation showing a lost reservation reply](workstation.png)

Use Zig 0.17.1. The package manifest pins Gooey by commit and content hash. Linux uses the Wayland CPU renderer. Install the Wayland, FreeType, HarfBuzz, Fontconfig, libpng and D-Bus development libraries and a system sans and monospace font.

    cd apps/workstation
    zig build test
    zig build
    ./zig-out/bin/latinum-workstation

Select a row or press J and K to navigate. Press F to toggle open transfers. Use Tab and Return to activate controls. Select TX-1842 and choose **Look up transfer**. A simulated reply confirms the hold. The balance retains its snapshot time and reconciliation remains unchecked.

The [shared interaction contract](../../contracts/ui/transfer-recovery.md) describes the connected design and remaining qualification scenarios. Tests exercise the Gooey accessibility tree under seeded input, reject an incorrect settlement expectation and check unsigned 128-bit formatting. The fixed fixtures fit this layout. Wider amounts, pagination, native assistive technology, performance and portability still need qualification before production use. The simulation is separate from VOPR, Holodeck and the protected financial models.
