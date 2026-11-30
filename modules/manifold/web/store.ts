/**
 * The data every Manifold window draws: the inventory, the catalog and the plans.
 *
 * The inventory and the catalog are server caches, read the same way: drawn at once from the
 * last copy this browser kept, then from the server's cache (which answers from memory, never
 * waiting for a build); the server rebuilds a stale cache in the background and an event says
 * when it lands. Nothing here waits for GitHub.
 *
 * With localStorage["manifold.fixtures"] = "1" every read answers from ./fixtures instead of the
 * server, for working on the views before the routes exist. It is a development switch only.
 */
import { ApiError, type ModuleAPI, useEvent } from "@hollis-labs/surface-page/sdk"
import { useCallback, useEffect, useState, useSyncExternalStore } from "react"
import {
  fixtureApply,
  fixtureCatalog,
  fixtureCreatePlan,
  fixturePlan,
  fixturePlans,
  fixtureSnapshot,
  fixturesOn,
} from "./fixtures"
import type { App, CacheState, Catalog, CatalogSnapshot, Change, Inventory, Plan, PlanEvent, Snapshot } from "./types"

/** While the server builds, re-read its cache this often in case an event is missed. */
const POLL_MS = 3000
/** While a plan is queued or running, re-read it this often in case an event is missed. */
const PLAN_POLL_MS = 2000

function errText(e: unknown): string {
  if (e instanceof ApiError) {
    const body = e.body as { error?: unknown } | null
    if (body && typeof body.error === "string" && body.error) return body.error
  }
  return e instanceof Error ? e.message : String(e)
}

/** A server cache as one store: what it holds (null before the first build) and its state. */
interface Cached<T> {
  data: T | null
  state: CacheState
}

interface CacheSpec<T> {
  /** localStorage key for this browser's copy. */
  key: string
  /** The copy is kept as the route sends it: {[field]: data, state}. */
  field: string
  /** The event topic that says the cache changed. */
  topic: string
  read: (api: ModuleAPI) => Promise<Cached<T>>
  refresh: (api: ModuleAPI) => Promise<CacheState>
}

function cacheStore<T>(spec: CacheSpec<T>) {
  function readKept(): Cached<T> | null {
    try {
      const raw = globalThis.localStorage?.getItem(spec.key)
      const kept = raw ? (JSON.parse(raw) as Record<string, unknown> & { state: CacheState }) : null
      const data = (kept?.[spec.field] as T | null | undefined) ?? null
      // A kept copy says nothing about the server now: it is not refreshing until the server says so.
      return data && kept ? { data, state: { ...kept.state, refreshing: false } } : null
    } catch {
      return null
    }
  }

  let current: Cached<T> | null = readKept()
  let fromServer = false
  const listeners = new Set<() => void>()

  function publish(next: Cached<T>, server: boolean) {
    // The server's first answer can be an empty cache (a new process, no store yet): keep what
    // the browser has until a build lands.
    const data = next.data ?? current?.data ?? null
    current = { data, state: next.state }
    fromServer = fromServer || server
    // Fixtures are never kept: turning the switch off must not leave them drawn.
    if (next.data && !fixturesOn()) {
      try {
        globalThis.localStorage?.setItem(spec.key, JSON.stringify({ [spec.field]: data, state: next.state }))
      } catch {
        // Storage full or off: the server's cache still serves.
      }
    }
    for (const fn of listeners) fn()
  }

  function subscribe(fn: () => void) {
    listeners.add(fn)
    return () => listeners.delete(fn)
  }

  let inflight: Promise<void> | null = null

  /** Read the server's cache; concurrent callers share one request. */
  function fetchNow(api: ModuleAPI): Promise<void> {
    inflight ??= spec
      .read(api)
      .then((s) => publish(s, true))
      .finally(() => {
        inflight = null
      })
    return inflight
  }

  return function useCached(api: ModuleAPI) {
    const snap = useSyncExternalStore(subscribe, () => current)
    const [error, setError] = useState("")
    const load = useCallback(
      () =>
        fetchNow(api).then(
          () => setError(""),
          (e) => setError(errText(e)),
        ),
      [api],
    )
    const refresh = useCallback(async () => {
      try {
        const state = await spec.refresh(api)
        publish({ data: current?.data ?? null, state }, true)
        setError("")
      } catch (e) {
        setError(errText(e))
      }
    }, [api])

    useEffect(() => void load(), [load])
    useEvent(spec.topic, () => void load())
    const refreshing = snap?.state.refreshing ?? false
    useEffect(() => {
      if (!refreshing) return
      const id = setInterval(() => void load(), POLL_MS)
      return () => clearInterval(id)
    }, [refreshing, load])

    return {
      data: snap?.data ?? null,
      state: snap?.state ?? null,
      /** True until the server has answered once: what is drawn is this browser's kept copy. */
      kept: !fromServer && !!snap?.data,
      error,
      load,
      refresh,
    }
  }
}

const idle: CacheState = { stale: false, refreshing: false }

const useInventory = cacheStore<Inventory>({
  key: "manifold.snapshot.v1",
  field: "inventory",
  topic: "manifold.changed",
  read: async (api) => {
    const s = fixturesOn() ? fixtureSnapshot() : await api.get<Snapshot>("apps")
    return { data: s.inventory, state: s.state }
  },
  refresh: (api) => (fixturesOn() ? Promise.resolve(idle) : api.post<CacheState>("refresh")),
})

/** One inventory for every Manifold window. */
export function useSnapshot(api: ModuleAPI) {
  const { data, ...rest } = useInventory(api)
  return { inv: data, ...rest }
}

const useCatalogCache = cacheStore<Catalog>({
  key: "manifold.catalog.v1",
  field: "catalog",
  topic: "manifold.catalog",
  read: async (api) => {
    const s = fixturesOn() ? fixtureCatalog() : await api.get<CatalogSnapshot>("catalog")
    return { data: s.catalog, state: s.state }
  },
  refresh: (api) => (fixturesOn() ? Promise.resolve(idle) : api.post<CacheState>("catalog/refresh")),
})

/** The catalog: the version line, Surface's modules and the presets. */
export function useCatalog(api: ModuleAPI) {
  const { data, ...rest } = useCatalogCache(api)
  return { catalog: data, ...rest }
}

/** A plan is still moving while it is queued or running. */
export function planLive(p?: Plan | null): boolean {
  return p?.status === "queued" || p?.status === "running"
}

/** Plans by id, as last read: a plan window reopened draws at once. */
const plans = new Map<string, Plan>()

function readPlan(api: ModuleAPI, id: string): Promise<Plan> {
  if (fixturesOn()) return new Promise((ok) => ok(fixturePlan(id)))
  return api.get<Plan>(`plans/${encodeURIComponent(id)}`)
}

/** One plan, kept current by "manifold.plan" and, while it runs, a poll. */
export function usePlan(api: ModuleAPI, id: string) {
  const [plan, setPlan] = useState<Plan | null>(() => plans.get(id) ?? null)
  const [error, setError] = useState("")
  const [applying, setApplying] = useState(false)
  const keep = useCallback(
    (p: Plan) => {
      if (p.id !== id) return
      plans.set(id, p)
      setPlan(p)
    },
    [id],
  )
  const load = useCallback(() => {
    if (!id) return Promise.resolve()
    return readPlan(api, id).then(
      (p) => {
        keep(p)
        setError("")
      },
      (e) => setError(errText(e)),
    )
  }, [api, id, keep])

  useEffect(() => {
    setPlan(plans.get(id) ?? null)
    void load()
  }, [id, load])
  useEvent<PlanEvent>("manifold.plan", (ev) => {
    if (ev.data?.id === id) void load()
  })
  const live = planLive(plan)
  useEffect(() => {
    if (!live) return
    const t = setInterval(() => void load(), PLAN_POLL_MS)
    return () => clearInterval(t)
  }, [live, load])

  /** Apply: open the pull request. The server says no (403, 409) in its own words. */
  const apply = useCallback(async () => {
    setApplying(true)
    try {
      const p = fixturesOn() ? fixtureApply(id) : await api.post<Plan>(`plans/${encodeURIComponent(id)}/apply`)
      keep(p)
      setError("")
    } catch (e) {
      setError(errText(e))
    } finally {
      setApplying(false)
    }
  }, [api, id, keep])

  return { plan, error, load, apply, applying }
}

/** The recent plans (no diffs), newest first, re-read when any plan changes. */
export function usePlans(api: ModuleAPI) {
  const [list, setList] = useState<Plan[] | null>(null)
  const [error, setError] = useState("")
  const load = useCallback(
    () =>
      (fixturesOn() ? Promise.resolve(fixturePlans()) : api.get<{ plans: Plan[] }>("plans")).then(
        (r) => {
          setList([...(r.plans ?? [])].sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at)))
          setError("")
        },
        (e) => setError(errText(e)),
      ),
    [api],
  )
  useEffect(() => void load(), [load])
  useEvent("manifold.plan", () => void load())
  const live = list?.some(planLive) ?? false
  useEffect(() => {
    if (!live) return
    const t = setInterval(() => void load(), PLAN_POLL_MS)
    return () => clearInterval(t)
  }, [live, load])
  return { plans: list, error, load }
}

/** Ask for a plan: POST /plans. The plan comes back queued. */
export async function createPlan(api: ModuleAPI, app: string, changes: Change[]): Promise<Plan> {
  try {
    const p = fixturesOn() ? fixtureCreatePlan({ app, changes }) : await api.post<Plan>("plans", { app, changes })
    plans.set(p.id, p)
    return p
  } catch (e) {
    throw new Error(errText(e))
  }
}

/** An app by id, key or repository (owner/name or name, any case), preferring an app over a
 * framework example: the server's Find. */
export function findApp(apps: App[], ref: string): App | undefined {
  const r = ref.trim()
  if (!r) return undefined
  const lower = r.toLowerCase()
  const matches = (a: App) => {
    const repo = a.repo.toLowerCase()
    return r === a.id || r === a.key || lower === repo || lower === repo.slice(repo.lastIndexOf("/") + 1)
  }
  let found: App | undefined
  for (const a of apps) {
    if (matches(a) && (!found || (found.kind !== "app" && a.kind === "app"))) found = a
  }
  return found
}
