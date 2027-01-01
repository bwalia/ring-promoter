import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { BlogShell, PostMeta } from "@/components/blog/blog-shell";
import { getPost, headings, listPosts, NO_POST_SLUG } from "@/lib/blog";
import { VideoCard } from "@/components/videos/video-card";
import { VideoPlayer } from "@/components/videos/video-player";
import { SITE_URL, videoHref, videosForPost } from "@/lib/videos";

export const dynamicParams = false;

export async function generateStaticParams() {
  const posts = await listPosts();
  // A static export needs at least one path; "_" renders as not found and is
  // left out of the Pages site (deploy-pages.yml).
  return posts.length ? posts.map((p) => ({ slug: p.slug })) : [{ slug: NO_POST_SLUG }];
}

export async function generateMetadata({ params }: { params: Promise<{ slug: string }> }): Promise<Metadata> {
  const p = await getPost((await params).slug);
  if (!p) return { title: "Post not found — Ring Promoter blog", robots: { index: false } };
  const url = `${SITE_URL}/blog/${p.slug}/`;
  const description = p.seoDescription || p.excerpt;
  return {
    title: `${p.seoTitle || p.title} — Ring Promoter blog`,
    description,
    alternates: { canonical: url },
    openGraph: {
      type: "article",
      title: p.title,
      description,
      url,
      publishedTime: p.publishedAt || undefined,
      authors: [p.author],
      tags: p.tags.map((t) => t.name),
      ...(p.featuredImage ? { images: [{ url: p.featuredImage }] } : {}),
    },
    twitter: { card: p.featuredImage ? "summary_large_image" : "summary", title: p.title, description },
  };
}

export default async function BlogPostPage({ params }: { params: Promise<{ slug: string }> }) {
  const p = await getPost((await params).slug);
  if (!p) notFound();
  const toc = headings(p.html);
  const [watch, ...moreVideos] = videosForPost(p.slug);
  const ld = {
    "@context": "https://schema.org",
    "@type": "BlogPosting",
    headline: p.title,
    description: p.seoDescription || p.excerpt,
    datePublished: p.publishedAt || undefined,
    author: { "@type": "Person", name: p.author },
    publisher: { "@type": "Organization", name: "Ring Promoter", url: SITE_URL },
    mainEntityOfPage: `${SITE_URL}/blog/${p.slug}/`,
    keywords: p.tags.map((t) => t.name).join(", "),
    ...(p.featuredImage ? { image: p.featuredImage } : {}),
  };

  return (
    <BlogShell>
      <script
        type="application/ld+json"
        // Escaped so a "</script>" in any text cannot end the tag early.
        dangerouslySetInnerHTML={{ __html: JSON.stringify(ld).replace(/</g, "\\u003c") }}
      />
      <article className="mx-auto max-w-6xl px-4 py-10 sm:px-6 sm:py-14">
        <nav aria-label="Breadcrumb" className="text-[13px] text-mk-subtle">
          <Link href="/blog/" className="transition-colors hover:text-mk-ink-2">
            Blog
          </Link>
        </nav>
        <h1 className="mt-3 max-w-4xl font-display text-balance text-[clamp(1.9rem,4.4vw,3.1rem)] font-bold leading-[1.06] tracking-[-0.03em] text-mk-ink">
          {p.title}
        </h1>
        <div className="mt-4">
          <PostMeta author={p.author} publishedAt={p.publishedAt} readingMinutes={p.readingMinutes} />
        </div>
        {p.tags.length > 0 && (
          <ul className="mt-4 flex flex-wrap gap-1.5" aria-label="Tags">
            {p.tags.map((t) => (
              <li key={t.slug} className="rounded-full border border-mk-ink/[0.12] px-2.5 py-0.5 text-[12px] text-mk-ink-2">
                {t.name}
              </li>
            ))}
          </ul>
        )}

        <div className="mt-10 grid gap-10 lg:grid-cols-[minmax(0,1fr)_260px]">
          <div className="min-w-0 max-w-[46rem]">
            {watch && (
              <section aria-labelledby="watch-h" className="mb-10">
                <h2 id="watch-h" className="mb-3 font-mono text-[11px] uppercase tracking-[0.12em] text-mk-subtle">
                  Watch the video version · {watch.duration}
                </h2>
                <VideoPlayer video={watch} />
                <p className="mt-3 text-[13px] text-mk-muted">
                  {watch.tagline}{" "}
                  <Link href={videoHref(watch)} className="font-medium text-mk-accent-text hover:underline">
                    Chapters and details →
                  </Link>
                </p>
              </section>
            )}
            <div className="mk-prose" dangerouslySetInnerHTML={{ __html: p.html }} />
          </div>
          <aside className="hidden lg:block">
            <div className="sticky top-20 space-y-8">
              {toc.length > 1 && (
                <nav aria-labelledby="toc-h">
                  <h2 id="toc-h" className="font-mono text-[11px] uppercase tracking-[0.12em] text-mk-subtle">
                    On this page
                  </h2>
                  <ol className="mt-3 space-y-2 border-l border-mk-ink/[0.08] text-[13px] leading-snug">
                    {toc.map((h) => (
                      <li key={h.id}>
                        <a href={`#${h.id}`} className="-ml-px block border-l border-transparent pl-3 text-mk-muted transition-colors hover:border-mk-accent hover:text-mk-ink">
                          {h.text}
                        </a>
                      </li>
                    ))}
                  </ol>
                </nav>
              )}
            </div>
          </aside>
        </div>

        {moreVideos.length > 0 && (
          <section aria-labelledby="videos-h" className="mt-16">
            <h2 id="videos-h" className="font-display text-xl font-bold text-mk-ink">
              See these levels in Ring Promoter
            </h2>
            <ul className="mt-5 grid gap-5 sm:grid-cols-2 lg:grid-cols-3">
              {moreVideos.map((v) => (
                <li key={v.slug}>
                  <VideoCard video={v} />
                </li>
              ))}
            </ul>
          </section>
        )}

        <section aria-labelledby="fits-h" className="mt-16 max-w-[46rem] rounded-2xl border border-mk-ink/[0.08] bg-mk-card p-6 sm:p-8">
          <p className="font-mono text-[11px] uppercase tracking-[0.12em] text-mk-accent-text">Ring Promoter</p>
          <h2 id="fits-h" className="mt-2 font-display text-xl font-bold text-mk-ink">
            Health-gated rings, enforced error budgets and an AI crew on every release
          </h2>
          <p className="mt-3 leading-relaxed text-mk-ink-2">
            One build is promoted ring by ring, from int to prod. Security and policy gates can stop it, an SLO&rsquo;s error budget can hold it, and a failed health check rolls it back without waiting for a person.
          </p>
          <p className="mt-5 flex flex-wrap gap-2.5">
            <a href="/technotes/" className="mk-cta">Read the technotes</a>
            <Link href="/videos/" className="mk-ghost">Watch the videos</Link>
          </p>
        </section>
      </article>
    </BlogShell>
  );
}
