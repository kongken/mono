import { Gate } from "@/components/Gate";
import { Layout } from "@/components/Layout";
import { Link, useRoute } from "@/lib/router";
import { SessionProvider } from "@/lib/session";
import DomainPage from "@/pages/domain/Domain";
import DomainsPage from "@/pages/domain/Domains";
import HomePage from "@/pages/Home";
import MailboxPage from "@/pages/Mailbox";
import MailPage from "@/pages/Mail";

function Routes() {
  const route = useRoute();
  if (route.name === "not-found")
    return (
      <section className="grid gap-3" data-testid="not-found">
        <h1 className="text-xl font-semibold">没有这个页面</h1>
        <Link to="/" className="justify-self-start text-sm text-primary underline-offset-4 hover:underline">回到我的邮箱</Link>
      </section>
    );
  return (
    <Gate>
      {route.name === "home" ? (
        <HomePage />
      ) : route.name === "mail" ? (
        <MailPage key={route.id} id={route.id} thread={route.thread} />
      ) : route.name === "domains" ? (
        <DomainsPage />
      ) : route.name === "domain" ? (
        <DomainPage key={route.id} id={route.id} />
      ) : (
        <MailboxPage key={route.id} id={route.id} />
      )}
    </Gate>
  );
}

export default function App() {
  return (
    <SessionProvider>
      <Layout>
        <Routes />
      </Layout>
    </SessionProvider>
  );
}
