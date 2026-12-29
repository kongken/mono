// The states of mailboxes, custom domains and purchases as the front ends name them. Each front end has its
// own words for them.

import { DomainStatus } from "@kongken/api-client/bff/mail/v1/domain_pb";
import { MailboxStatus } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { PurchaseState } from "@kongken/api-client/bff/mail/v1/purchase_pb";

export type BoxState = "provisioning" | "failed" | "active" | "suspended" | "expired" | "cancelled" | "deleted";
export type DomainState = BoxState | "pending_dns";
export type Stage = "waiting" | "confirming" | "provisioning" | "completed" | "closed" | "refunding" | "refunded";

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

const STAGE: Record<PurchaseState, Stage | undefined> = {
  [PurchaseState.UNSPECIFIED]: undefined,
  [PurchaseState.AWAITING_PAYMENT]: "waiting",
  [PurchaseState.CONFIRMING]: "confirming",
  [PurchaseState.PROVISIONING]: "provisioning",
  [PurchaseState.COMPLETED]: "completed",
  [PurchaseState.CLOSED]: "closed",
  [PurchaseState.REFUNDING]: "refunding",
  [PurchaseState.REFUNDED]: "refunded",
};

/** The value of a state in a request; an unknown name, "" included, is "any state" (0). */
const valueOf = (states: Record<number, string | undefined>, name: string) => Number(Object.entries(states).find(([, v]) => v === name)?.[0] ?? 0);

/** A state this build does not know is shown as the one in which nothing can be done yet. */
export const stateOf = (s: MailboxStatus): BoxState => BOX[s] ?? "provisioning";
export const domainStateOf = (s: DomainStatus): DomainState => DOMAIN[s] ?? "provisioning";

/** An unknown state of a purchase must not invite to pay: it is shown as being confirmed. */
export const stageOf = (s: PurchaseState): Stage => STAGE[s] ?? "confirming";

export const statusOf = (name: string): MailboxStatus => valueOf(BOX, name);
export const domainStatusOf = (name: string): DomainStatus => valueOf(DOMAIN, name);
