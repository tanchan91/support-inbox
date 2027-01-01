import { ApiError } from '../api/client'

type Props = { error: Error; onRetry?: () => void }

export function ErrorNotice({ error, onRetry }: Props) {
  const fields = error instanceof ApiError ? error.fields : undefined
  return (
    <div className="error" role="alert">
      <p>{error.message}</p>
      {fields && (
        <ul>
          {Object.entries(fields).map(([name, message]) => (
            <li key={name}>
              {name}: {message}
            </li>
          ))}
        </ul>
      )}
      {onRetry && (
        <button type="button" onClick={onRetry}>
          Thử lại
        </button>
      )}
    </div>
  )
}
