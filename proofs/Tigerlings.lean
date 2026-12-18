import Std

/- Synthetic ledger arithmetic over natural numbers. All amounts are minor
units. Nothing here assumes a particular database or machine representation. -/
namespace Latinum

theorem chunk_bound (count limit : Nat) :
    min count limit ≤ limit ∧ min count limit + (count - min count limit) = count := by
  omega

theorem balanced (debit credit amount : Nat) (funded : amount ≤ debit) :
    (debit - amount) + (credit + amount) = debit + credit := by
  omega

def reserve (stored : Option Nat) (offered : Nat) : Option Nat :=
  match stored with
  | none => some offered
  | some existing => some existing

theorem stable_retry (stored : Option Nat) (first again : Nat) :
    reserve (reserve stored first) again = reserve stored first := by
  cases stored <;> rfl

theorem no_overdraft (debits credits amount : Nat) (funded : debits + amount ≤ credits) :
    credits - (debits + amount) + amount = credits - debits := by
  omega

theorem exact_minor_units (whole fraction : Nat) (bounded : fraction < 100) :
    (100 * whole + fraction) / 100 = whole ∧
    (100 * whole + fraction) % 100 = fraction := by
  omega

theorem split_conserves (src a b c x y z : Nat) (funded : x + y + z ≤ src) :
    (src - (x + y + z)) + (a + x) + (b + y) + (c + z) = src + a + b + c := by
  omega

theorem exchange_conserves_each_unit (a b c d x y : Nat)
    (first : x ≤ a) (second : y ≤ d) :
    (a - x) + (b + x) = a + b ∧ (c + y) + (d - y) = c + d := by
  omega

theorem hold_resolution (free reserved capture : Nat) (fits : capture ≤ reserved) :
    free + (reserved - capture) + capture = free + reserved := by
  omega

theorem expired_excludes_live (issued ttl now : Nat) (expired : issued + ttl ≤ now) :
    ¬ (now < issued + ttl) := by
  omega

theorem sweep (debits credits : Nat) :
    debits + (credits - debits) = credits + (debits - credits) := by
  omega

theorem threshold_round_trip (balance threshold : Nat) (fits : threshold ≤ balance) :
    balance - threshold + threshold = balance := by
  omega

theorem headroom (balance amount cap : Nat) (valid : balance ≤ cap) :
    amount ≤ cap - balance ↔ balance + amount ≤ cap := by
  omega

theorem downward_correction (booked intended : Nat) (tooMuch : intended ≤ booked) :
    booked - (booked - intended) = intended := by
  omega

theorem capacity (used cost limit : Nat) (inRange : used ≤ limit) :
    used + cost ≤ limit ↔ cost ≤ limit - used := by
  omega

theorem window_releases (used retired cost limit : Nat)
    (known : retired ≤ used) (allowed : used + cost ≤ limit + retired) :
    used - retired + cost ≤ limit := by
  omega

end Latinum
