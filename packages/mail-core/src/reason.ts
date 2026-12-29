import { ConnectError } from "@connectrpc/connect";
import { ErrorDetailSchema } from "@kongken/api-client/bff/mail/v1/error_pb";

/** The machine-readable reason of a refused call (ErrorDetail.reason), or "". */
export const reasonOf = (e: unknown): string => ConnectError.from(e).findDetails(ErrorDetailSchema)[0]?.reason ?? "";
