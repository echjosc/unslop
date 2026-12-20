# PHP

## Recipes

```just
setup:
    mise install
    composer install

dev:
    php -S localhost:8080 -t public    # or your app server (FrankenPHP, Docker)

fix:
    vendor/bin/php-cs-fixer fix        # without --allow-risky=yes

test:
    vendor/bin/phpunit --testsuite unit --testdox

check-fast:
    vendor/bin/php-cs-fixer fix --dry-run --diff
    vendor/bin/phpstan analyse --memory-limit=1G
    vendor/bin/phpunit --testsuite unit

check:
    vendor/bin/php-cs-fixer fix --dry-run --diff
    vendor/bin/phpstan analyse --memory-limit=1G
    vendor/bin/phpunit
```

## Checks worth adding early

- **PHPStan with a baseline.** Generate a baseline for today's errors, require new code to pass at a high level, and raise the level over time.
- **`declare(strict_types=1);`** in every file, enforced by PHP-CS-Fixer.
- **No superglobals** (`$_GET`, `$_POST` and so on) outside the request layer, enforced with a PHPStan rule or a simple grep check.
- **PHPUnit** for domain logic, with the database behind an interface you can fake.

## Verification

- A `call` tool that starts the app and sends saved requests.
- For legacy apps without tests: characterization tests that record current output for key pages before agents change them.
