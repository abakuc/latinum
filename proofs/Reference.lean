import Std

namespace LedgerReference

-- An accepted prefix cannot become visible when any later leg fails.
def publish (before proposed : Nat) (closed valid : Bool) : Nat :=
  if closed && valid then proposed else before

theorem linked_failure (before proposed : Nat) (closed : Bool) :
    publish before proposed closed false = before := by
  cases closed <;> rfl

theorem open_chain (before proposed : Nat) (valid : Bool) :
    publish before proposed false valid = before := by
  rfl

theorem linked_success (before proposed : Nat) :
    publish before proposed true true = proposed := by
  rfl

-- Legs in two units. The fee goes to a third account in the source unit.
theorem fx_fee (payer desk feeAccount inventory recipient sell buy fee : Nat)
    (funded : sell + fee ≤ payer) (liquid : buy ≤ inventory) :
    payer - (sell + fee) + (desk + sell) + (feeAccount + fee) = payer + desk + feeAccount ∧
    inventory - buy + (recipient + buy) = inventory + recipient := by
  omega

-- The synthetic quote uses 3 destination units per 2 source units, rounded down.
theorem quote_floor (sell : Nat) :
    2 * (sell * 3 / 2) ≤ sell * 3 ∧ sell * 3 < 2 * (sell * 3 / 2 + 1) := by
  omega

def applyReturn (principal used requested : Nat) (fresh bound : Bool) : Nat :=
  if fresh && bound then
    if used + requested ≤ principal then used + requested else used
  else used

theorem no_over_return (p used r : Nat) (fresh bound : Bool) (prior : used ≤ p) :
    used ≤ applyReturn p used r fresh bound ∧ applyReturn p used r fresh bound ≤ p := by
  unfold applyReturn
  split
  · split <;> omega
  · omega

theorem return_retry (p used r : Nat) (bound : Bool) :
    applyReturn p used r false bound = used := by rfl

theorem unrelated_return (p used r : Nat) (fresh : Bool) :
    applyReturn p used r fresh false = used := by cases fresh <;> rfl

theorem partial_then_full (p r : Nat) (valid : r ≤ p) :
    applyReturn p (applyReturn p 0 r true true) (p - r) true true = p := by
  simp [applyReturn, valid, Nat.add_sub_of_le valid]

theorem return_conservation (payer merchant original returned : Nat)
    (funded : original ≤ payer) (fits : returned ≤ original) :
    payer - original + returned + (merchant + original - returned) = payer + merchant := by
  omega

theorem balance_cap (posted pending available cap : Nat)
    (valid : posted + pending ≤ available) :
    posted + pending + min cap (available - (posted + pending)) ≤ available := by
  omega

theorem combined_overflow (debits pending amount : Nat)
    (fits : debits + pending + amount < 2^128) :
    debits + amount < 2^128 ∧ pending + amount < 2^128 := by
  omega

theorem timeout_conversion (now seconds : Nat) (clock : now < 2^63)
    :
    now + seconds * 1000000000 < 2^63 ↔ seconds * 1000000000 < 2^63 - now := by
  omega

theorem timeout_boundary :
    (2^63 - 1000000000 : Nat) + 1 * 1000000000 = 2^63 := by decide

theorem import_order (debit credit time : Nat)
    (later : max debit credit < time) : debit < time ∧ credit < time := by
  omega

theorem forward_page (last next : Nat) (after : last + 1 ≤ next) : last < next := by omega

theorem reverse_page (last next : Nat) (positive : 0 < last)
    (before : next ≤ last - 1) : next < last := by omega

-- Cardinalities of the mutually exclusive mode selections.
theorem exclusive_modes (pending post void : Nat)
    (valid : pending + post + void ≤ 1) (closing : pending = 1) :
    post = 0 ∧ void = 0 := by omega

end LedgerReference

namespace LedgerUnits

-- A fractional part is already right-padded to seven digits.
theorem recover_scale7 (major fraction : Nat) (fits : fraction < 10000000) :
    (major * 10000000 + fraction) / 10000000 = major ∧
    (major * 10000000 + fraction) % 10000000 = fraction := by
  omega

-- Funding posts once from funding to escrow. Payment posts from escrow
-- to beneficiary. Only the second transfer consumes escrow credit.
theorem posted_totals (funded paid : Nat) (covered : paid ≤ funded) :
    funded + paid + 0 = 0 + funded + paid ∧
    funded - paid + paid = funded := by
  omega

theorem bounded_scale7 (spent amount : Nat) (within : spent + amount ≤ 100 * 10000000) :
    spent + amount < 2147483648 ∧
    (spent + amount ≥ 500000000 ↔ (spent + amount) / 10000000 ≥ 50) := by
  omega

end LedgerUnits

namespace Capture

-- The whole hold leaves pending. Only capture is posted, on both sides.
theorem partial_conservation (hold capture : Nat) (positive : 0 < capture)
    (bounded : capture ≤ hold) :
    capture + (hold - capture) = hold ∧
    (hold - capture) + capture = hold ∧
    hold - capture < hold := by
  omega

example : ¬ ((71 : Nat) ≤ 70) := by decide

end Capture
