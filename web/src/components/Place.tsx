import { sourceHref, type Report } from "../lib/report";
import { link } from "../lib/styles";
import { cn } from "../lib/utils";

/** A file and line, linked to the head commit when the report says where the repository is. */
export function Place({ report, file, line, className }: { report: Report; file: string; line: number; className?: string }) {
  if (!file) return null;
  const text = line > 0 ? `${file}:${line}` : file;
  const href = sourceHref(report, file, line);
  return href ? (
    <a className={cn(link, "text-faint", className)} href={href}>
      {text}
    </a>
  ) : (
    <>{text}</>
  );
}
