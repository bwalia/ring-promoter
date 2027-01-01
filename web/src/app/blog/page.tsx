import type { Metadata } from "next";
import Link from "next/link";
import { BlogShell, PostMeta } from "@/components/blog/blog-shell";
import { listPosts } from "@/lib/blog";
import { SITE_URL } from "@/lib/videos";

export const metadata: Metadata = {
  title: "Blog — Ring Promoter",
  description: "Writing on release promotion, CI/CD, DevSecOps, SRE and error budgets from the Ring Promoter team.",
  alternates: { canonical: `${SITE_URL}/blog/` },
  openGraph: { type: "website", title: "Ring Promoter blog", url: `${SITE_URL}/blog/` },
};

export default async function BlogIndex() {
  const posts = await listPosts();
  const [lead, ...rest] = posts;
  return (
    <BlogShell>
      <div className="mx-auto max-w-6xl px-4 py-12 sm:px-6 sm:py-16">
        <p className="font-mono text-[12px] uppercase tracking-[0.12em] text-mk-accent-text">Blog</p>
        <h1 className="mt-3 max-w-3xl font-display text-balance text-[clamp(2rem,4.6vw,3.2rem)] font-bold leading-[1.05] tracking-[-0.03em] text-mk-ink">
          Notes on shipping safely
        </h1>
        <p className="mt-4 max-w-2xl text-[17px] leading-relaxed text-mk-muted">
          Release promotion, CI/CD, DevSecOps, SRE and error budgets: what works, in what order, and why.
        </p>

        {!lead ? (
          <p className="mt-14 rounded-xl border border-mk-ink/[0.08] bg-mk-card px-5 py-6 text-mk-muted">
            No posts yet. Meanwhile, the <a className="text-mk-accent-text underline underline-offset-4" href="/technotes/">technotes</a> cover how Ring Promoter works.
          </p>
        ) : (
          <>
            <Link
              href={`/blog/${lead.slug}/`}
              className="group mt-12 block rounded-2xl border border-mk-ink/[0.08] bg-mk-card p-6 transition-colors hover:border-mk-accent/40 sm:p-8"
            >
              <PostMeta author={lead.author} publishedAt={lead.publishedAt} readingMinutes={lead.readingMinutes} />
              <h2 className="mt-3 max-w-4xl font-display text-balance text-[clamp(1.5rem,3.2vw,2.2rem)] font-bold leading-[1.1] tracking-[-0.02em] text-mk-ink transition-colors group-hover:text-mk-accent-text">
                {lead.title}
              </h2>
              {lead.excerpt && <p className="mt-3 max-w-3xl leading-relaxed text-mk-ink-2">{lead.excerpt}</p>}
              <span className="mt-5 inline-block text-sm font-medium text-mk-accent-text">Read the post →</span>
            </Link>
            {rest.length > 0 && (
              <ul className="mt-6 divide-y divide-mk-ink/[0.07] border-t border-mk-ink/[0.07]">
                {rest.map((p) => (
                  <li key={p.slug} className="py-6">
                    <PostMeta author={p.author} publishedAt={p.publishedAt} readingMinutes={p.readingMinutes} />
                    <Link href={`/blog/${p.slug}/`} className="mt-2 block font-display text-xl font-bold leading-snug text-mk-ink transition-colors hover:text-mk-accent-text">
                      {p.title}
                    </Link>
                    {p.excerpt && <p className="mt-2 max-w-3xl text-[15px] leading-relaxed text-mk-muted">{p.excerpt}</p>}
                  </li>
                ))}
              </ul>
            )}
          </>
        )}
      </div>
    </BlogShell>
  );
}
