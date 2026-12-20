//! Revision facts are classified by the host using the pinned catalogue.
//! Low bits record publication, decision currency, exactness and recovery.
use crate::ACCEPT;

#[no_mangle]
pub extern "C" fn template_decide(state: u32, event: u32, facts: u32) -> i32 {
    match state {
        0 | 17 | 39 | 55 | 79 => transition(state, event, facts),
        _ => -1,
    }
}

fn transition(state: u32, event: u32, facts: u32) -> i32 {
    if state >= 80 || event >= 4 || facts > if matches!(event, 1 | 2) { 3 } else { 1 } {
        return -1;
    }
    let evidence = state & 15;
    let next = match (state >> 4, event, facts) {
        (0, 0, 1) => 16 | evidence | 1,
        (1, 1, 3) => 32 | evidence | 6,
        (2, 2, 3) => 48 | evidence | 6,
        (3, 3, 1) => 64 | evidence | 8,
        _ => return state as i32,
    };
    ACCEPT | next as i32
}

#[test]
fn template_corpus() {
    let mut seen = std::collections::BTreeSet::new();
    for row in include_str!("../tests/template.txt").lines() {
        let [s, e, f, out]: [u32; 4] = row
            .split_ascii_whitespace()
            .map(|v| v.parse().unwrap())
            .collect::<Vec<_>>()
            .try_into()
            .unwrap();
        assert!(seen.insert((s, e, f)));
        assert_eq!(transition(s, e, f), out as i32, "{row}");
        assert_eq!(
            template_decide(s, e, f),
            if matches!(s, 0 | 17 | 39 | 55 | 79) {
                out as i32
            } else {
                -1
            }
        );
    }
    assert_eq!(seen.len(), 960);
    assert_eq!(template_decide(0, 0, 2), -1);
    assert_eq!(template_decide(17, 1, 4), -1);
}
