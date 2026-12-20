//! One ledger or account registration. No write, retry or permission is
//! inferred from these bits. Only the host can supply verified facts.
use crate::ACCEPT;

// Separate export keeps the frozen transfer model numbers unchanged.
#[no_mangle]
pub extern "C" fn directory_decide(state: u32, event: u32, fact: u32) -> i32 {
    match state {
        0 | 9 | 19 | 31 => transition(state, event, fact),
        _ => -1,
    }
}

fn transition(state: u32, event: u32, fact: u32) -> i32 {
    if state >= 32 || event >= 4 || fact > 1 {
        return -1;
    }
    let evidence = state & 7;
    let next = match (state >> 3, event, fact) {
        (0, 0, 1) => 8 | evidence | 1,  // Reserve
        (1, 1, 1) => 16 | evidence | 2, // Create
        (2, 2, 1) => 16 | evidence | 2, // Recover the same identity
        (2, 3, 1) => 24 | evidence | 4, // Confirm authoritative readback
        _ => return state as i32,
    };
    ACCEPT | next as i32
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn all_checked_directory_transitions() {
        let mut seen = [false; 256];
        for row in include_str!("../tests/directory.txt").lines() {
            let [s, e, f, out]: [u32; 4] = row
                .split_ascii_whitespace()
                .map(|v| v.parse().unwrap())
                .collect::<Vec<_>>()
                .try_into()
                .unwrap();
            let index = (8 * s + 2 * e + f) as usize;
            assert!(!seen[index], "duplicate: {row}");
            seen[index] = true;
            assert_eq!(transition(s, e, f), out as i32, "{row}");
            let expected = if matches!(s, 0 | 9 | 19 | 31) {
                out as i32
            } else {
                -1
            };
            assert_eq!(directory_decide(s, e, f), expected, "{row}");
        }
        assert!(seen.into_iter().all(|v| v));
    }

    #[test]
    fn reject_invalid_encodings_before_evaluating_a_guard() {
        for (s, e, f) in [
            (32, 0, 1),
            (0, 4, 0),
            (19, 3, 2),
            (31, u32::MAX, 1),
            (u32::MAX, 0, 1),
            (0, 0, u32::MAX),
        ] {
            assert_eq!(directory_decide(s, e, f), -1);
        }
    }
}
