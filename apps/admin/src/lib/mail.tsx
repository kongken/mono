import { availability } from "./availability";
import { mailAdmin } from "./rpc";

const mail = availability("mail-admin", () => mailAdmin.listDomainUsage({}));

/** Whether OzMail is there to be administered. */
export const MailProvider = mail.Provider;
export const useMail = mail.use;
