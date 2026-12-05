import { PageHeader } from '../app/ui'

const LEGAL_DOCS: Record<'terms' | 'privacy' | 'aup', { title: string; sections: { h: string; p: string }[] }> = {
  terms: {
    title: 'Terms of Service',
    sections: [
      { h: 'The account and the pool', p: 'One account gives you one shared resource pool: 1 core CPU (100%), 1 GB RAM and 10 GB disk to start. Linking Discord adds +1 GB RAM while linked. Game/app servers, LXC containers and KVM VMs all draw from the same pool; VMs reserve at 2× their size. Resources bought in the Resource Store are permanent; membership bonuses last while the membership is active.' },
      { h: 'Runtime', p: 'Containers and VMs consume Runtime while they exist (1 hour of Runtime per hour). Every account starts with 3 days. Tokens buy more Runtime (1 token = 1 day; 2 days with Plus or above). At zero, VPS workloads stop; top up within 3 days to restore them as-left, after which they are deleted.' },
      { h: 'Idle workloads', p: 'Game/app servers idle for 48 hours are parked, then hibernated, and deleted after a further 7 days. Paid dedicated workloads are exempt from the pool, Runtime, queue and idle policy.' },
      { h: 'Currencies', p: 'Credits, Tokens and Funds are separate, non-convertible ledger balances. Credits buy permanent resources. Tokens buy memberships and Runtime. Funds (EUR) pay for dedicated workloads and snapshot add-ons. Top-up packs are EUR 1 / 5 / 10. Paid workloads are billed monthly from Funds; unpaid at renewal they stop and are deleted 3 days later.' },
      { h: 'Earning', p: 'You can earn Tokens and Credits through the Claim Centre: a daily claim, sponsored links, Discord activity (linking, invites, and a 500-Token server boost reward). There are no surveys on this platform. Fraudulent claims (replayed, expired or forged completions) are reversed and count toward enforcement.' },
      { h: 'Enforcement', p: 'Crossing a limit or suspicious activity suspends all free workloads for 1 hour (level 1). Repeat offences within 30 days escalate: 24 hours (level 2), account review (level 3), termination for illegal abuse (level 4). Every step is on your Standing page, and levels 2–4 can be appealed by support ticket. Paid workloads are not suspended by enforcement.' },
      { h: 'Availability', p: 'The free tier is best-effort with a start queue at capacity. Backups for game/app servers (5 slots) are included; container/VM snapshots are a paid add-on. We may change limits and prices for the free tier with notice in the panel; DECIDED launch figures are the ones shown in the panel.' },
    ],
  },
  privacy: {
    title: 'Privacy Policy',
    sections: [
      { h: 'What we store', p: 'Your account (username, argon2id password hash — never the password), your workloads and their configuration, your three ledger balances with a full append-only history, your standing and audit records, your support tickets, and — if you link it — your Discord username. Cloud-init passwords for VMs are write-only: passed to the node at creation, never stored or shown again.' },
      { h: 'Sessions', p: 'Login sessions are opaque tokens; only a SHA-256 hash of each token is stored, and sessions expire after 7 days or on logout.' },
      { h: 'What we do not do', p: 'We do not sell account data, we do not run surveys, and we do not track you for third-party advertising profiles. Ad banners are served from panel configuration; the earning providers (sponsored links) receive only the claim token needed to credit you.' },
      { h: 'Visibility', p: 'Your standing record and audit log are visible to you in full — the same record admins see. Support tickets are visible only to you and staff. The public status page shows aggregate counts only.' },
      { h: 'Your choices', p: 'You can unlink Discord at any time (the +1 GB RAM bonus ends with it). Account deletion and data export are handled by support ticket until self-serve tooling ships.' },
    ],
  },
  aup: {
    title: 'Acceptable Use Policy',
    sections: [
      { h: 'Prohibited', p: 'Cryptocurrency mining; denial-of-service attacks or traffic flooding; port scanning or probing third-party systems; spam and unsolicited bulk mail (SMTP is blocked on the free tier); hosting or distributing illegal content; malware; credential theft and phishing; evading bans or suspensions with alternate accounts; farming claims, invites or boosts with fake accounts; reselling free-tier resources.' },
      { h: 'Signals and enforcement', p: 'Repeated over-allocation attempts, claim fraud (replayed, expired or forged tokens), abuse-scan findings and alt-account signals feed the enforcement ladder: 1-hour suspension, then 24 hours, then account review, then termination for illegal categories. Every signal and step is recorded on your Standing page.' },
      { h: 'Appeals', p: 'If you believe a signal or suspension is wrong, open a suspension-appeal ticket linked to the standing entry. Appeals are reviewed by a human against the same record you can see.' },
      { h: 'Paid workloads', p: 'The same prohibitions apply to paid workloads. Enforcement does not suspend paid workloads, but illegal use can end the account, and with it paid services, after review.' },
    ],
  },
}

/** Terms / Privacy / AUP (Phase 8 template text, unchanged content):
 * the figures state the rules exactly as the platform implements
 * them; the owner adopts final text before public launch. */
export default function LegalPage({ doc }: { doc: 'terms' | 'privacy' | 'aup' }) {
  const d = LEGAL_DOCS[doc]
  return (
    <div data-testid={`legal-${doc}`}>
      <PageHeader title={d.title} />
      <div className="card legal-doc" style={{ marginTop: 16 }}>
        <p className="sub" style={{ marginTop: 0 }}>
          <b>Template text.</b> These pages state the rules exactly as the platform implements them today (the
          one-number rule: if a figure here ever disagrees with the panel, the panel is wrong and must be fixed).
          The owner must have the final text reviewed and adopted before public launch.
        </p>
        {d.sections.map((s) => (
          <div key={s.h} style={{ marginTop: 18 }}>
            <h4>{s.h}</h4>
            <p className="sub" style={{ margin: 0 }}>{s.p}</p>
          </div>
        ))}
      </div>
    </div>
  )
}
