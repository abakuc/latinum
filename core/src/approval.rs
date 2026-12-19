//! Synthetic GBP profile. Times are milliseconds. A negative result is refusal.
const DAY: i64 = 86_400_000;
const LIMIT: i32 = 10_000;

#[no_mangle]
pub extern "C" fn exposure(spent: i32, amount: i32, at: i64, now: i64) -> i32 {
    if !(0..=LIMIT).contains(&spent) || !(1..=LIMIT).contains(&amount) || at < 0 || now < at {
        return -1;
    }
    if now - at >= DAY {
        return spent;
    }
    match spent + amount {
        n if n <= LIMIT => n,
        _ => -1,
    }
}

/// With no sealed tier, return the required quorum. On a vote, return
/// 0 for pending, 1 for release. Never lower the original quorum.
#[no_mangle]
pub extern "C" fn quorum(spent: i32, amount: i32, sealed: i32, votes: i32) -> i32 {
    if !(0..=LIMIT).contains(&spent) || !(1..=LIMIT - spent).contains(&amount) {
        return -1;
    }
    let required = if spent + amount >= 5_000 { 2 } else { 1 };
    if sealed == 0 && votes == 0 {
        return required;
    }
    if !(required..=2).contains(&sealed) || !(1..=sealed).contains(&votes) {
        return -1;
    }
    i32::from(votes == sealed)
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn window_and_quorum() {
        assert_eq!(exposure(1, 9999, 0, DAY - 1), LIMIT);
        assert_eq!(exposure(1, 9999, 0, DAY), 1);
        assert_eq!(exposure(1, 1, 2, 1), -1);
        for spent in 0..=LIMIT {
            for amount in [0, 1, 4999, 5000, LIMIT - spent, LIMIT - spent + 1, i32::MAX] {
                let tier = quorum(spent, amount, 0, 0);
                if amount == 0 || amount > LIMIT - spent {
                    assert_eq!(tier, -1);
                } else {
                    assert_eq!(tier, if spent + amount >= 5000 { 2 } else { 1 });
                    assert_eq!(quorum(spent, amount, tier, tier), 1);
                    assert_eq!(quorum(spent, amount, 2, 1), 0);
                    assert_eq!(quorum(spent, amount, 1, 1), if tier == 2 { -1 } else { 1 });
                }
            }
        }
    }
}
