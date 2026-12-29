"use client";

import { useEffect } from "react";
import { movedTo } from "../lib/route";

export function OldAddress() {
  useEffect(() => {
    const page = movedTo(window.location.hash);
    if (page) window.location.replace(page);
  }, []);
  return null;
}
