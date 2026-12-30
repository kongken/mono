import { availability } from "./availability";
import { billingAdmin } from "./rpc";

const billing = availability("billing-admin", () => billingAdmin.listPayments({ pageSize: 1 }));

/** Whether there are payments to be administered. */
export const BillingProvider = billing.Provider;
export const useBilling = billing.use;
