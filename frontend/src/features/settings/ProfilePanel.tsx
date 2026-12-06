import { ImageUpIcon, Trash2Icon } from "lucide-react";
import { type FormEvent, useId, useRef, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { UserAvatar } from "@/features/topnav/UserAvatar";
import {
  useChangePassword,
  useRemoveAvatar,
  useUpdateProfile,
  useUploadAvatar,
} from "@/lib/api/account";
import { useMe } from "@/lib/api/auth";
import { useClientConfig } from "@/lib/api/config";
import { apiErrorMessage } from "@/lib/api/errors";
import type { User } from "@/lib/api/types";

const AVATAR_TYPES = "image/png,image/jpeg,image/gif,image/webp";

export function FormError({ error, fallback }: { error: unknown; fallback: string }) {
  if (!error) return null;
  return (
    <p className="text-destructive text-sm" role="alert">
      {apiErrorMessage(error, fallback)}
    </p>
  );
}

export function ProfilePanel() {
  const user = useMe().data;
  if (!user) return null;
  return (
    <div className="flex flex-col gap-6">
      <AvatarCard user={user} />
      {/* Remount after a save so the form shows the stored (trimmed) values. */}
      <ProfileCard key={`${user.username}\n${user.display_name}\n${user.email}`} user={user} />
      <PasswordCard />
    </div>
  );
}

function AvatarCard({ user }: { user: User }) {
  const maxKB = useClientConfig().data?.max_avatar_kb;
  const upload = useUploadAvatar();
  const remove = useRemoveAvatar();
  const input = useRef<HTMLInputElement>(null);
  const busy = upload.isPending || remove.isPending;

  const onFile = (file: File | undefined) => {
    if (!file) return;
    if (maxKB && file.size > maxKB * 1024) {
      toast.error(`The image is larger than ${maxKB} KB.`);
      return;
    }
    upload.mutate(file, {
      onSuccess: () => toast.success("Avatar updated"),
      onError: (e) => toast.error(apiErrorMessage(e, "Could not upload the avatar.")),
    });
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle>Avatar</CardTitle>
        <CardDescription>
          PNG, JPEG, GIF or WebP{maxKB ? `, up to ${maxKB} KB` : ""}. It is cropped to a square and
          resized to 256×256. Without one, your initials are shown.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-wrap items-center gap-4">
        <UserAvatar
          username={user.username}
          name={user.display_name}
          src={user.avatar_url ?? undefined}
          className="size-20 [&_[data-slot=avatar-fallback]]:text-2xl"
        />
        <div className="flex flex-wrap gap-2">
          <input
            ref={input}
            type="file"
            accept={AVATAR_TYPES}
            className="hidden"
            onChange={(e) => {
              onFile(e.target.files?.[0]);
              e.target.value = ""; // allow picking the same file again
            }}
          />
          <Button variant="outline" disabled={busy} onClick={() => input.current?.click()}>
            <ImageUpIcon /> {upload.isPending ? "Uploading…" : "Upload image"}
          </Button>
          {user.avatar_url && (
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() =>
                remove.mutate(undefined, {
                  onSuccess: () => toast.success("Avatar removed"),
                  onError: (e) => toast.error(apiErrorMessage(e, "Could not remove the avatar.")),
                })
              }
            >
              <Trash2Icon /> Remove
            </Button>
          )}
        </div>
      </CardContent>
    </Card>
  );
}

function ProfileCard({ user }: { user: User }) {
  const id = useId();
  const update = useUpdateProfile();
  const [username, setUsername] = useState(user.username);
  const [displayName, setDisplayName] = useState(user.display_name);
  const [email, setEmail] = useState(user.email);
  const changed =
    username.trim() !== user.username ||
    displayName.trim() !== user.display_name ||
    email.trim() !== user.email;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    update.mutate(
      { username: username.trim(), display_name: displayName.trim(), email: email.trim() },
      { onSuccess: () => toast.success("Profile saved") },
    );
  };

  return (
    <Card>
      <form onSubmit={submit} className="flex flex-col gap-6">
        <CardHeader>
          <CardTitle>Profile</CardTitle>
          <CardDescription>
            Your username is what you sign in with. The display name is shown in the menu.
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-username`}>Username</Label>
            <Input
              id={`${id}-username`}
              value={username}
              autoComplete="username"
              spellCheck={false}
              required
              minLength={2}
              maxLength={32}
              onChange={(e) => setUsername(e.target.value)}
            />
            <p className="text-muted-foreground text-xs">
              Letters, digits, “.”, “_” and “-”. Changing it is recorded in your log.
            </p>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-display`}>Display name</Label>
            <Input
              id={`${id}-display`}
              value={displayName}
              autoComplete="name"
              maxLength={100}
              placeholder={user.username}
              onChange={(e) => setDisplayName(e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-2 sm:col-span-2">
            <Label htmlFor={`${id}-email`}>Email</Label>
            <Input
              id={`${id}-email`}
              type="email"
              value={email}
              autoComplete="email"
              maxLength={254}
              placeholder="Optional"
              onChange={(e) => setEmail(e.target.value)}
            />
          </div>
          <div className="sm:col-span-2">
            <FormError error={update.error} fallback="Could not save the profile." />
          </div>
        </CardContent>
        <CardFooter className="justify-end gap-2">
          {changed && (
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                setUsername(user.username);
                setDisplayName(user.display_name);
                setEmail(user.email);
                update.reset();
              }}
            >
              Cancel
            </Button>
          )}
          <Button type="submit" disabled={!changed || update.isPending}>
            {update.isPending ? "Saving…" : "Save profile"}
          </Button>
        </CardFooter>
      </form>
    </Card>
  );
}

function PasswordCard() {
  const id = useId();
  const minLength = useClientConfig().data?.password_min_length ?? 8;
  const username = useMe().data?.username ?? "";
  const change = useChangePassword();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [localError, setLocalError] = useState<string | null>(null);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if ([...next].length < minLength) {
      setLocalError(`The new password must be at least ${minLength} characters.`);
      return;
    }
    if (next !== confirm) {
      setLocalError("The new passwords don't match.");
      return;
    }
    setLocalError(null);
    change.mutate(
      { current_password: current, new_password: next },
      {
        onSuccess: () => {
          setCurrent("");
          setNext("");
          setConfirm("");
          toast.success("Password changed. Your other sessions were signed out.");
        },
      },
    );
  };

  return (
    <Card>
      <form onSubmit={submit} className="flex flex-col gap-6">
        <CardHeader>
          <CardTitle>Password</CardTitle>
          <CardDescription>
            Changing your password signs out every other session. This one stays signed in.
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-4 sm:grid-cols-2">
          {/* Lets password managers attach the new password to the right account. */}
          <input type="text" autoComplete="username" value={username} readOnly hidden />
          <div className="flex flex-col gap-2 sm:col-span-2">
            <Label htmlFor={`${id}-current`}>Current password</Label>
            <Input
              id={`${id}-current`}
              type="password"
              value={current}
              autoComplete="current-password"
              required
              onChange={(e) => setCurrent(e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-new`}>New password</Label>
            <Input
              id={`${id}-new`}
              type="password"
              value={next}
              autoComplete="new-password"
              required
              onChange={(e) => setNext(e.target.value)}
            />
            <p className="text-muted-foreground text-xs">At least {minLength} characters.</p>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor={`${id}-confirm`}>Confirm new password</Label>
            <Input
              id={`${id}-confirm`}
              type="password"
              value={confirm}
              autoComplete="new-password"
              required
              onChange={(e) => setConfirm(e.target.value)}
            />
          </div>
          <div className="sm:col-span-2">
            {localError ? (
              <p className="text-destructive text-sm" role="alert">
                {localError}
              </p>
            ) : (
              <FormError error={change.error} fallback="Could not change the password." />
            )}
          </div>
        </CardContent>
        <CardFooter className="justify-end">
          <Button type="submit" disabled={change.isPending || !current || !next || !confirm}>
            {change.isPending ? "Changing…" : "Change password"}
          </Button>
        </CardFooter>
      </form>
    </Card>
  );
}
