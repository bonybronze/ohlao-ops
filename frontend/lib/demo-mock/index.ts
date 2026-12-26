import { DEMO_AUTH_PASSWORD, DEMO_AUTH_USERNAME, DEMO_UNHANDLED, parsePath } from "./fixtures"
import { handleDemoMutation } from "./mutations"
import { handleDemoCoreGet } from "./core-routes"
import { handleDemoRuntimeGet } from "./runtime-routes"
import { handleDemoNewAPIGet } from "./newapi-routes"
import { handleDemoOpsGet } from "./ops-routes"

export { DEMO_AUTH_PASSWORD, DEMO_AUTH_USERNAME }

export async function demoApiFetch<T>(rawPath: string, options: RequestInit = {}): Promise<T> {
  const method = (options.method ?? "GET").toUpperCase()
  const { pathname, params } = parsePath(rawPath)

  const mutation = handleDemoMutation<T>(pathname, method, options)
  if (mutation !== DEMO_UNHANDLED) return mutation

  const core = handleDemoCoreGet<T>(pathname, params)
  if (core !== DEMO_UNHANDLED) return core

  const runtime = handleDemoRuntimeGet<T>(pathname, params)
  if (runtime !== DEMO_UNHANDLED) return runtime

  const newapi = handleDemoNewAPIGet<T>(pathname, params)
  if (newapi !== DEMO_UNHANDLED) return newapi

  const ops = handleDemoOpsGet<T>(pathname, params)
  if (ops !== DEMO_UNHANDLED) return ops

  return {} as T
}
