import { StrictMode } from "react"
import { createRoot } from "react-dom/client"

import "@/index.css"
import { DashboardPage } from "@/components/dashboard/dashboard-page"
import { Toaster } from "@/components/ui/sonner"
import { TooltipProvider } from "@/components/ui/tooltip"

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <TooltipProvider delayDuration={200}>
      <DashboardPage />
      <Toaster position="top-center" closeButton />
    </TooltipProvider>
  </StrictMode>
)
