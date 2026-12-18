forbid (principal, action, resource)
when {
  !context.current ||
  principal.tenant != resource.tenant ||
  principal.ledger != resource.ledger
};

permit (principal, action in [Latinum::Action::"propose", Latinum::Action::"cancel"], resource)
when { principal.maker && principal == resource.author };

permit (principal, action in [Latinum::Action::"approve", Latinum::Action::"reject"], resource)
when { principal.checker && principal.human && context.steppedUp };

forbid (principal, action in [Latinum::Action::"approve", Latinum::Action::"reject"], resource)
when { principal == resource.author };
