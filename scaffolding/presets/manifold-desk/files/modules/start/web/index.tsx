import type { ModuleWeb } from "@hollis-labs/surface-page/sdk"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Text } from "@/components/ui/text"

function Start() {
  return (
    <div className="flex h-full flex-col gap-4 overflow-auto p-4">
      <Card>
        <CardHeader>
          <CardTitle>This app starts here</CardTitle>
          <CardDescription>Your app-owned module</CardDescription>
        </CardHeader>
        <CardContent>
          <Text>Build your app in modules/start. Select shared modules in manifold.yaml when you need them.</Text>
        </CardContent>
      </Card>
    </div>
  )
}

export default { views: { "start/main": Start } } satisfies ModuleWeb
