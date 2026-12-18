//! Fixed model inputs for differential regression. The independent proof
//! workflow remains authoritative for the model and its reference semantics.
#[test]
fn finite_rows() {
    let mut counts = [0; 3];
    for row in include_str!("transitions.txt").lines() {
        let [model, state, event, facts, expected]: [u32; 5] = row
            .split_whitespace()
            .map(|n| n.parse().unwrap())
            .collect::<Vec<_>>()
            .try_into()
            .unwrap();
        let got = latinum_decisions::transition(model, state, event, facts);
        assert_eq!(got, expected as i32, "{row}");
        counts[model as usize] += 1;
    }
    assert_eq!(counts, [400, 384, 168]);
}
