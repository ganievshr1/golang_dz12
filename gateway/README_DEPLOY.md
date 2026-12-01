# Учебный стенд на Ubuntu 24.04

Понадобятся ВМ x86-64 с публичным IP, 2 vCPU и 2 ГБ RAM.
Замените VM_IP адресом своей машины.

## 1. Передать исходники

На компьютере откройте WSL в корне finance-services. Создайте архив
исходников без истории Git, локального .env и собранных бинарных файлов.

```bash
tar --exclude=.git --exclude=.env --exclude=bin -czf /tmp/finance-services-hw12.tar.gz .
scp /tmp/finance-services-hw12.tar.gz ubuntu@VM_IP:/tmp/
ssh ubuntu@VM_IP
```

## 2. Подготовить ВМ

```bash
sudo apt update
sudo apt install -y make curl docker.io docker-compose-v2
sudo systemctl enable --now docker
sudo docker compose version

curl -fL https://github.com/pressly/goose/releases/download/v3.24.1/goose_linux_x86_64 -o /tmp/goose
sudo install -m 0755 /tmp/goose /usr/local/bin/goose
goose -version
```

## 3. Настроить и запустить

```bash
mkdir -p ~/finance-services
tar -xzf /tmp/finance-services-hw12.tar.gz -C ~/finance-services
cd ~/finance-services
cp -n .env.example .env
nano .env
make compose-up COMPOSE='sudo docker compose'
sudo docker compose ps
curl -i http://127.0.0.1:8080/ready
```

В .env задайте собственный пароль PostgreSQL и соответствующий DATABASE_URL.
Миграции выполняются в начале make compose-up.

## 4. Проверить с компьютера

Если включён сетевой фильтр провайдера, разрешите вход на TCP 8080
со своего IP. Для теста на машине с UFW добавьте правило для своего CLIENT_IP:

```bash
sudo ufw allow from CLIENT_IP to any port 8080 proto tcp
```

На клиентском компьютере:

```bash
curl -i http://VM_IP:8080/ping
curl -i http://VM_IP:8080/api/transactions
```