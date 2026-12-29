// The states of mailboxes and custom domains as the two front ends name them. Each front end has its
// own words for them.

import { DomainStatus } from "@kongken/api-client/bff/mail/v1/domain_pb";
import { MailboxStatus } from "@kongken/api-client/bff/mail/v1/mailbox_pb";

export type BoxState = "provisioning" | "failed" | "active" | "suspended" | "expired" | "cancelled" | "deleted";
export type DomainState = BoxState | "pending_dns";

const BOX: Record<MailboxStatus, BoxState | undefined> = {
  [MailboxStatus.UNSPECIFIED]: undefined,
  [MailboxStatus.PROVISIONING]: "provisioning",
  [MailboxStatus.FAILED]: "failed",
  [MailboxStatus.ACTIVE]: "active",
  [MailboxStatus.SUSPENDED]: "suspended",
  [MailboxStatus.EXPIRED]: "expired",
  [MailboxStatus.CANCELLED]: "cancelled",
  [MailboxStatus.DELETED]: "deleted",
};

const DOMAIN: Record<DomainStatus, DomainState | undefined> = {
  [DomainStatus.UNSPECIFIED]: undefined,
  [DomainStatus.PROVISIONING]: "provisioning",
  [DomainStatus.FAILED]: "failed",
  [DomainStatus.PENDING_DNS]: "pending_dns",
  [DomainStatus.ACTIVE]: "active",
  [DomainStatus.SUSPENDED]: "suspended",
  [DomainStatus.EXPIRED]: "expired",
  [DomainStatus.CANCELLED]: "cancelled",
  [DomainStatus.DELETED]: "deleted",
};

/** The value of a state in a request; an unknown name, "" included, is "any state" (0). */
const valueOf = (states: Record<number, string | undefined>, name: string) => Number(Object.entries(states).find(([, v]) => v === name)?.[0] ?? 0);

/** A state this build does not know is shown as the one in which nothing can be done yet. */
export const stateOf = (s: MailboxStatus): BoxState => BOX[s] ?? "provisioning";
export const domainStateOf = (s: DomainStatus): DomainState => DOMAIN[s] ?? "provisioning";

export const statusOf = (name: string): MailboxStatus => valueOf(BOX, name);
export const domainStatusOf = (name: string): DomainStatus => valueOf(DOMAIN, name);
