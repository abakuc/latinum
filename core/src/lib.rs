//! Pure decision boundary. Bits 0..2 hold evidence, bits 3..5 the stage.
//! Results retain the state in the low byte and signal acceptance with bit 8.
//! An invalid encoding returns -1. A refusal preserves the entire state.
mod approval;
mod directory;
mod template;
const ACCEPT: i32 = 256;

fn dimensions(model: u32, event: u32) -> Option<(u32, u32)> {
    match (model, event) {
        (0, 0..=4) => Some((5, 1)),
        (1, 1) => Some((4, 3)),
        (1, 0 | 2..=4) => Some((4, 1)),
        (2, 0) => Some((3, 3)),
        (2, 1) => Some((3, 1)),
        (2, 2) => Some((3, 0)),
        _ => None,
    }
}

/// The raw finite relation also covers unreachable pre-states for comparison.
/// Hosts must call decide, which rejects invalid stored states.
#[no_mangle]
pub extern "C" fn transition(model: u32, state: u32, event: u32, facts: u32) -> i32 {
    let Some((stages, required)) = dimensions(model, event) else {
        return -1;
    };
    if state >= stages * 8 || facts > required {
        return -1;
    }
    if facts != required {
        return state as i32;
    }
    let flags = state & 7;
    let next = match (model, state >> 3, event) {
        (0, 0, 0) => 8 | flags | 1,              // durable intent
        (0, 1, 1) | (0, 2, 2) => 16 | flags | 2, // original identity
        (0, 2, 3) => 24 | flags | 4,
        (0, 2, 4) => 32 | flags | 4,
        (1, 0, 0) => 8 | flags | 1,
        (1, 1, 1) => 16 | flags | 6,             // atomic first effect
        (1, 2, 2) | (1, 3, 4) => 16 | flags | 4, // identical receipt
        (1, 2, 3) => 24 | flags | 2,
        (2, 0, 0) => 8 | flags | 3,
        (2, 1, 1) => 16 | flags | 4,
        (2, 2, 2) => 0,
        _ => return state as i32,
    };
    ACCEPT | next as i32
}

/// Only canonical reachable states may be restored in a running service.
#[no_mangle]
pub extern "C" fn decide(model: u32, state: u32, event: u32, facts: u32) -> i32 {
    match (model, state) {
        (0, 0 | 9 | 19 | 31 | 39) | (1, 0 | 9 | 23 | 31) | (2, 0 | 11 | 23) => {
            transition(model, state, event, facts)
        }
        _ => -1,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn lost_reply() {
        assert_eq!(decide(0, 0, 0, 1), ACCEPT + 9);
        assert_eq!(decide(0, 9, 1, 1), ACCEPT + 19);
        assert_eq!(decide(0, 19, 2, 0), 19);
        assert_eq!(decide(0, 19, 2, 1), ACCEPT + 19);
        assert_eq!(decide(0, 19, 3, 1), ACCEPT + 31);
        assert_eq!(decide(0, 31, 2, 1), 31);
    }
    #[test]
    fn crash_before_ack() {
        assert_eq!(decide(1, 9, 3, 1), 9);
        assert_eq!(decide(1, 9, 1, 3), ACCEPT + 23);
        assert_eq!(decide(1, 23, 1, 3), 23);
        assert_eq!(decide(1, 23, 2, 1), ACCEPT + 23);
        assert_eq!(decide(1, 23, 3, 1), ACCEPT + 31);
        assert_eq!(decide(1, 31, 4, 0), 31);
    }
    #[test]
    fn fail_closed() {
        assert_eq!(decide(2, 0, 0, 1), 0);
        assert_eq!(decide(2, 11, 1, 0), 11);
        assert_eq!(decide(2, 11, 1, 1), ACCEPT + 23);
        assert_eq!(decide(2, 23, 2, 0), ACCEPT);
        for args in [
            (3, 0, 0, 1),
            (0, 8, 1, 1),
            (1, 9, 1, 4),
            (2, 23, 2, 1),
            (2, 0, 3, 0),
        ] {
            assert_eq!(decide(args.0, args.1, args.2, args.3), -1)
        }
    }
}
