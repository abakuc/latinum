# Named transfers and corrections

Run `./latinum` to keep the local approval queue, send journal and TigerBeetle replica across restarts. Follow the [team walkthrough](connected.md#who-does-what) for registration and activation. Choose one organisation and currency for everyone. Use synthetic data only.

## Try a split and correction

1. Sign in as a payment operator. Under **New transfer**, select **Split transfer**. Use ID `purchase` and reference `INV-1`. Credit `beneficiary` with 9.80 and `revenue:fees` with 0.20. Preview the debit and credit pairs and required votes. Submit with your passkey.
2. Review the posting list in a separate reviewer session and approve. If the rolling total requires two reviewers, sign in as a different reviewer for the second vote. Wait for settlement. Each leg has a reservation and a settlement ID.
3. Use **Partial refund**, ID `refund-1`, reference `R1`, original `purchase`, debit `beneficiary` and amount 0.0001. Complete review again. This returns 1,000 integer units to escrow.
4. Use **Reverse outstanding amount**, ID `correction`, reference `R3` and original `purchase`. Preview 9.7999 plus 0.20. Approve and inspect **Trial balance** and **Accounts → Statement**. The original and both corrections remain visible. The built-in quick payment form uses a fixed beneficiary and has no template to reverse. Use named payments for corrections.
5. Open **Transfer evidence** in history. Compare the seal, approvals and per-leg IDs with the versionless evidence route. Local reconciliation has no protected qualification.

## Configure the books

Copy a workspace in config.yml, keep its team and use a distinct scope such as `north/cad7`. The two persistent tenant keys are north and south. A lower-case three-letter currency code followed by 7 selects scale seven. An operator can append scopes and chart entries on restart. Existing team IDs, ordering, roles, account names and types must remain stable. Each workspace accepts up to 61 custom accounts in addition to funding, escrow and beneficiary. For example

```yaml
    accounts:
      "liabilities:customers:rom": liability
      "revenue:fees": revenue
```

Assets and expenses are debit-normal. Liabilities, equity and revenue are credit-normal. Named payments debit escrow and can only credit another credit-normal account in this ledger. Every account starts at zero. An explicit synthetic funding transfer debits funding and credits escrow for 10,000 major units on first use. No FX is implied by registering another currency. Reports show gross posted totals. The terminal prints every leg. The native viewer accepts the original simple beneficiary history and currencies only.

## API example

In the operator's signed-in browser, send this JSON to POST `/transfers/preview`. Amounts are decimal strings of whole units. A split accepts 2 through 16 legs. The console offers two.

```json
{
  "transferId": "purchase",
  "request": {
    "template": "split",
    "reference": "INV-1",
    "metadata": {"channel": "shop"},
    "postings": [
      {"debit": "escrow", "credit": "beneficiary", "amount": "98000000"},
      {"debit": "escrow", "credit": "revenue:fees", "amount": "2000000"}
    ]
  }
}
```

Inspect the canonical plan and required approvals. Add the returned digest as top-level previewDigest, POST to `/transfers` and complete the passkey challenge through `/finish`. A changed request needs a new preview. Retry the same request and digest with the same scoped transfer ID. After a lost response look up `/transfers/purchase` first. A missing current snapshot means the outcome is unknown. Do not submit a replacement ID. A released approval can still be awaiting ledger confirmation. Linked reservations and linked settlements are two separate atomic batches.

Read `/accounts/beneficiary/statement`, `/trial-balance` and `/transfers/purchase/evidence` at the same revision. The evidence includes delivery receipt digests in provider profiles. See the [API](../contracts/openapi/sandbox.yaml) and [proof boundaries](../contracts/programme.md).

## Disposable RabbitMQ profiles

On Linux x86-64 with local Docker Compose and the [sandbox prerequisites](connected.md), run one command at a time.

```sh
./latinum --profile aws
./latinum --profile cloudflare
./latinum --profile gcp
./latinum --profile postgres
```

These commands start a fresh local lab, including TigerBeetle and RabbitMQ. Use the invitation path printed at startup. Stopping the lab discards the profile, including passkeys and ledger data. The default persistent launcher does not start RabbitMQ.

The provider stores release and batch records plus CDC projections with conditional audit and inbox or outbox writes. AWS uses Floci DynamoDB, Cloudflare uses Miniflare Durable Objects, GCP uses Floci Firestore and postgres uses a pinned PostgreSQL container. Identity, approvals and the sender journal use local SQLite, except on postgres, where they live in a separate PostgreSQL schema per private directory that the host gateway reaches only through a unix socket in the run's private work directory. No transaction spans the provider-store records and that schema. The connected CI matrix uses the same worker with a disposable test directory. These runs do not exercise hosted services, cloud IAM or disaster recovery.

## Pin a transfer definition

Use the versionless `POST /transfers/preview` and `POST /transfers` routes. The optional top-level integer `templateRevision` selects the expected revision. Read `plan.templateRevision` from the preview and return it with the exact request and preview digest. The console does this automatically. Existing clients can omit it and remain bound through the digest. Retry the original instruction with the same transfer ID, contents, revision and digest.

Payment, split, refund and reversal currently publish revision 1. The resolver catalogue is compiled into the service. A client cannot add a definition or change which revision is active. A trusted host must persist a catalogue change conditionally on the same scope revision used for votes. A stale preview requires another preview. An open instruction superseded by a catalogue change needs a new ID and fresh approvals. A committed release always uses its recorded resolver and original posting identities during recovery.

The second resolver in the [supersession comparison](../approval/catalogue_test.go) exists only inside the test process. There is no live activation endpoint. See the [reviewed specification](../specs/templates/README.md).
