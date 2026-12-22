import { useLogin } from "@refinedev/core";
import { useState, type FormEvent } from "react";

import { InputPassword } from "@/components/refine-ui/form/input-password";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import type { LoginInput } from "@/lib/auth";

export function SignInForm() {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");

  const { mutate: login, isPending } = useLogin<LoginInput>();

  function handleSignIn(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();

    login({
      email,
      password,
    });
  }

  return (
    <div className="flex min-h-svh flex-col items-center justify-center px-6 py-8">
      <div className="mb-8 flex flex-col items-center gap-3">
        <img
          src="/swellfin-favicon.png"
          alt="swellfin"
          width={88}
          height={88}
          className="size-22 rounded-2xl object-contain"
        />

        <span className="text-3xl font-bold tracking-tight">swellfin</span>
      </div>

      <Card className="w-full max-w-md">
        <CardHeader>
          <CardTitle className="text-2xl font-semibold">Sign in</CardTitle>

          <CardDescription>Sign in to your workspace.</CardDescription>
        </CardHeader>

        <CardContent>
          <form onSubmit={handleSignIn} className="space-y-6">
            <div className="flex flex-col gap-2">
              <Label htmlFor="email">Email</Label>

              <Input
                id="email"
                name="email"
                type="email"
                autoComplete="email"
                placeholder="you@example.com"
                value={email}
                onChange={(event) => setEmail(event.target.value)}
                required
                disabled={isPending}
              />
            </div>

            <div className="flex flex-col gap-2">
              <Label htmlFor="password">Password</Label>

              <InputPassword
                id="password"
                name="password"
                autoComplete="current-password"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                required
                disabled={isPending}
              />
            </div>

            <Button type="submit" size="lg" className="w-full" disabled={isPending}>
              {isPending ? "Signing in..." : "Sign in"}
            </Button>
          </form>
        </CardContent>
      </Card>

      <footer className="mt-8 text-center text-xs text-muted-foreground">
        Built with ❤️ by codifystudios
      </footer>
    </div>
  );
}
