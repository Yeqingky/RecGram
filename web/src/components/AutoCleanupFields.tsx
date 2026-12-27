import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { cn } from '@/lib/utils';

export interface AutoCleanupValues {
  auto_delete_original_after_convert: boolean;
  auto_delete_converted_after_send: boolean;
  auto_delete_original_after_send: boolean;
}

interface Props {
  idPrefix: string;
  values: AutoCleanupValues;
  onChange: (values: AutoCleanupValues) => void;
  className?: string;
}

export default function AutoCleanupFields({
  idPrefix,
  values,
  onChange,
  className,
}: Props) {
  const update = (key: keyof AutoCleanupValues, checked: boolean) => {
    const next = { ...values, [key]: checked };
    if (next.auto_delete_original_after_convert) {
      next.auto_delete_original_after_send = false;
    }
    onChange(next);
  };
  const convertId = `${idPrefix}-auto-delete-original-after-convert`;
  const convertedId = `${idPrefix}-auto-delete-converted-after-send`;
  const originalId = `${idPrefix}-auto-delete-original-after-send`;

  return (
    <div className={cn('flex flex-col gap-4', className)}>
      <div className="flex items-center justify-between gap-4">
        <Label htmlFor={convertId}>转码完成后自动删除原始文件</Label>
        <Switch
          id={convertId}
          checked={values.auto_delete_original_after_convert}
          onCheckedChange={(checked) =>
            update('auto_delete_original_after_convert', checked)
          }
        />
      </div>
      <div className="flex items-center justify-between gap-4">
        <Label htmlFor={convertedId}>发送完成后自动删除转码文件</Label>
        <Switch
          id={convertedId}
          checked={values.auto_delete_converted_after_send}
          onCheckedChange={(checked) =>
            update('auto_delete_converted_after_send', checked)
          }
        />
      </div>
      <div className="flex items-center justify-between gap-4">
        <Label
          htmlFor={originalId}
          className={cn(
            values.auto_delete_original_after_convert &&
              'text-muted-foreground',
          )}
        >
          发送完成后自动删除原始文件
        </Label>
        <Switch
          id={originalId}
          checked={values.auto_delete_original_after_send}
          disabled={values.auto_delete_original_after_convert}
          onCheckedChange={(checked) =>
            update('auto_delete_original_after_send', checked)
          }
        />
      </div>
    </div>
  );
}
