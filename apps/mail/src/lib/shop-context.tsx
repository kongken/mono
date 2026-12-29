import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { purchases } from "./rpc";
import { useSession } from "./session";

const ShopContext = createContext(false);

/** Whether mailboxes are sold here. False until the server says so, and while it cannot be asked. */
export const useShopOpen = () => useContext(ShopContext);

/** Asks once per account whether anything is sold, for the entries that lead to buying. */
export function ShopProvider({ children }: { children: ReactNode }) {
  const { session } = useSession();
  const user = session.status === "signed-in" ? session.user.id : "";
  const [open, setOpen] = useState(false);
  useEffect(() => {
    setOpen(false);
    if (!user) return;
    let current = true;
    purchases.listOffers({}).then(
      (res) => current && setOpen(res.enabled),
      () => undefined,
    );
    return () => {
      current = false;
    };
  }, [user]);
  return <ShopContext.Provider value={open}>{children}</ShopContext.Provider>;
}
