import "./index.css"
import { mountPage } from "@hollis-labs/surface-page"
import { galleryViews } from "@hollis-labs/surface-page/gallery"
// The views of this app's modules, by module id: written by `manifold generate` from
// cmd/manifold/manifold.yaml (make generate). Each module's views are modules/<id>/web/index.tsx.
import { app, meta, modules } from "../web/src/generated/manifold"

// core adds the Components window (the gallery) to the apps menu; it draws every installed registry item.
mountPage({ app, meta, modules, core: galleryViews })
