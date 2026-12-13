import { Link } from "react-router";

export function NotFoundRoute() {
  return (
    <section className="m-auto flex flex-col items-center gap-2 text-center">
      <h1 className="text-2xl tracking-tight">Nothing kept here</h1>
      <Link to="/" className="rounded-sm text-sm text-link underline-offset-4 outline-hidden hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring">
        Back to your moments
      </Link>
    </section>
  );
}
