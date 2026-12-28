import { lazy, Suspense } from "react"
import type { ReactNode } from "react"
import { ConfirmProvider } from "./management-confirm"
import { Box, type ManagementPageProps } from "./management/shared"

export type { ManagementPageProps }

const Subscriptions = lazy(() => import("./management/subscriptions"))
const PolicyPage = lazy(() => import("./management/policy"))
const Connections = lazy(() => import("./management/connections"))
const Routing = lazy(() => import("./management/routing"))
const Logs = lazy(() => import("./management/logs"))
const Settings = lazy(() => import("./management/settings"))
const Backups = lazy(() => import("./management/backups"))
const Cores = lazy(() => import("./management/cores"))
const Updates = lazy(() => import("./management/updates"))
const Tools = lazy(() => import("./management/tools"))

export function ManagementPage(props: ManagementPageProps) {
  const { page, ...p } = props
  let node: ReactNode
  switch (page) {
    case "subscriptions":
      node = <Subscriptions {...p} />
      break
    case "groups":
    case "overrides":
      node = <PolicyPage {...p} />
      break
    case "connections":
      node = <Connections {...p} />
      break
    case "rules":
      node = <Routing {...p} />
      break
    case "logs":
      node = <Logs {...p} />
      break
    case "settings":
      node = <Settings {...p} />
      break
    case "backups":
      node = <Backups {...p} />
      break
    case "cores":
      node = <Cores {...p} />
      break
    case "updates":
      node = <Updates {...p} />
      break
    case "tools":
      node = <Tools {...p} />
      break
    default:
      node = <Box>未识别页面：{page}</Box>
  }
  return (
    <div className="mx-auto min-w-0 max-w-[92rem] space-y-3.5" key={page}>
      <ConfirmProvider>
        <Suspense
          fallback={
            <Box>
              <p className="text-sm text-muted-foreground">正在加载页面…</p>
            </Box>
          }
        >
          {node}
        </Suspense>
      </ConfirmProvider>
    </div>
  )
}
