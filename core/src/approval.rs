//! Synthetic fixed-point profiles. Times are milliseconds. A negative result is refusal.
const DAY: i64 = 86_400_000;
const LIMIT: i32 = 10_000;

#[no_mangle]
pub extern "C" fn exposure(spent: i32, amount: i32, at: i64, now: i64) -> i32 {
    exposure_at(LIMIT, spent, amount, at, now)
}
#[no_mangle]
pub extern "C" fn exposure7(spent: i32, amount: i32, at: i64, now: i64) -> i32 {
    exposure_at(1_000_000_000, spent, amount, at, now)
}
fn exposure_at(limit: i32, spent: i32, amount: i32, at: i64, now: i64) -> i32 {
    if !(0..=limit).contains(&spent) || !(1..=limit).contains(&amount) || at < 0 || now < at {
        return -1;
    }
    if now - at >= DAY {
        return spent;
    }
    match spent + amount {
        n if n <= limit => n,
        _ => -1,
    }
}

/// With no sealed tier, return the required quorum. On a vote, return
/// 0 for pending, 1 for release. Never lower the original quorum.
#[no_mangle]
pub extern "C" fn quorum(spent: i32, amount: i32, sealed: i32, votes: i32) -> i32 {
    quorum_at(LIMIT, spent, amount, sealed, votes)
}
#[no_mangle]
pub extern "C" fn quorum7(spent: i32, amount: i32, sealed: i32, votes: i32) -> i32 {
    quorum_at(1_000_000_000, spent, amount, sealed, votes)
}
fn quorum_at(limit: i32, spent: i32, amount: i32, sealed: i32, votes: i32) -> i32 {
    if !(0..=limit).contains(&spent) || !(1..=limit - spent).contains(&amount) {
        return -1;
    }
    let required = if spent + amount >= limit / 2 { 2 } else { 1 };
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
    fn scale_seven() {
        assert_eq!(quorum7(0, 499_999_999, 0, 0), 1);
        assert_eq!(quorum7(499_999_999, 1, 0, 0), 2);
        assert_eq!(quorum7(499_999_999, 1, 1, 1), -1);
        assert_eq!(quorum7(999_999_999, 1, 2, 2), 1);
        assert_eq!(quorum7(999_999_999, 2, 2, 2), -1);
        assert_eq!(exposure7(1_000_000_000, 1_000_000_000, 0, 1), -1);
        assert_eq!(exposure7(1, 999_999_999, 0, 1), 1_000_000_000);
    }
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
