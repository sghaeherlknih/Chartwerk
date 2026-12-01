/**
 * Class-name helper used by the UI components: joins conditional classes and lets later Tailwind
 * utilities override earlier conflicting ones.
 */
import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]): string {
  return twMerge(clsx(inputs));
}
